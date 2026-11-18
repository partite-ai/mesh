package graph

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/webhook"
)

func webhookHandlerTestResolver(t *testing.T) *Resolver {
	t.Helper()
	r, txDB := subscriptionResolver(t)
	r.meshQueries = configuration.NewMeshQueries(txDB)
	r.webhookDestinationQueries = configuration.NewWebhookDestinationQueries(txDB)
	r.webhookHandlerQueries = configuration.NewWebhookHandlerQueries(txDB)
	r.webhookHandlerArtifactQueries = configuration.NewWebhookHandlerArtifactQueries(txDB)
	r.webhookHandlerCallQueries = configuration.NewWebhookHandlerCallQueries(txDB)

	ctx := context.Background()
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{CallTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })
	r.webhookRuntime = webhookRuntime
	return r
}

// prepareAndRun runs a prepared operation's steps in ctx: prepare, then the
// resolver with what prepare returned. The server runs them in the same order,
// with the resolver in a transaction of its own.
func prepareAndRun[P, R any](ctx context.Context, prepare func(context.Context) (P, error), run func(context.Context) (R, error)) (R, error) {
	prepared, err := prepare(ctx)
	if err != nil {
		var zero R
		return zero, err
	}
	return run(context.WithValue(ctx, preparedResultKey{}, prepared))
}

func createWebhookDestinationIn(ctx context.Context, r *Resolver, input model.NewWebhookDestination) (*configuration.WebhookDestination, error) {
	m := &mutationResolver{r}
	return prepareAndRun(ctx,
		func(ctx context.Context) (createWebhookDestinationPrepared, error) {
			return m.prepareCreateWebhookDestination(ctx, input)
		},
		func(ctx context.Context) (*configuration.WebhookDestination, error) {
			return m.CreateWebhookDestination(ctx, input)
		})
}

func updateWebhookDestinationIn(ctx context.Context, r *Resolver, id configuration.WebhookDestinationID, input model.UpdateWebhookDestination) (*configuration.WebhookDestination, error) {
	m := &mutationResolver{r}
	return prepareAndRun(ctx,
		func(ctx context.Context) (updateWebhookDestinationPrepared, error) {
			return m.prepareUpdateWebhookDestination(ctx, id, input)
		},
		func(ctx context.Context) (*configuration.WebhookDestination, error) {
			return m.UpdateWebhookDestination(ctx, id, input)
		})
}

// codeUpload is the id of an upload holding handler code.
func codeUpload(t *testing.T, r *Resolver, code string) *string {
	t.Helper()
	upload := pendingUpload(t, r, []byte(code))
	return &upload
}

func TestWebhookHandlerLifecycle(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	dest, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:       model.WebhookHandlerTypeJavascript,
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
			Config:     graphql.OmittableOf[any](map[string]any{"secret": "s"}),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, dest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Type != configuration.WebhookHandlerTypeJavaScript || first.Config["secret"] != "s" {
		t.Fatalf("handler = %+v", first)
	}

	// New code replaces the artifact and deletes the old one.
	_, err = updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() { return; }`)),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, dest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second.ArtifactID == first.ArtifactID {
		t.Fatal("new code did not get a new artifact")
	}
	if second.Config["secret"] != "s" {
		t.Errorf("config changed to %v when only code was updated", second.Config)
	}
	if _, err := r.webhookHandlerArtifactQueries.GetWebhookHandlerArtifact(ctx, first.ArtifactID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("old artifact still exists: %v", err)
	}

	// Code that does not load is refused.
	_, err = updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle( {`)),
		}),
	})
	if err == nil {
		t.Error("script with a syntax error was accepted")
	}

	// A script over the size limit is refused.
	big := "export function handle() {}\n//" + strings.Repeat("x", webhook.WebhookHandlerMaxScriptSizeBytes)
	_, err = updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, big)),
		}),
	})
	if err == nil {
		t.Error("script over the size limit was accepted")
	}

	// A null handler removes the handler and its artifact.
	_, err = updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf[*model.WebhookHandlerUpdateInput](nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, dest.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("handler still exists: %v", err)
	}
	if _, err := r.webhookHandlerArtifactQueries.GetWebhookHandlerArtifact(ctx, second.ArtifactID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("artifact still exists: %v", err)
	}
}

// TestRecentWebhookHandlerCalls checks that a destination keeps its five
// newest calls, that they read back as they were recorded, and that they are
// deleted with the destination.
func TestRecentWebhookHandlerCalls(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	dest, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:       model.WebhookHandlerTypeJavascript,
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		err := r.webhookHandlerCallQueries.CreateWebhookHandlerCall(ctx, &configuration.WebhookHandlerCallCreateParams{
			WebhookDestinationID: dest.ID,
			Outcome:              configuration.WebhookHandlerCallRejected,
			Status:               http.StatusUnauthorized,
			Message:              fmt.Sprintf("call %d", i),
			Error:                "",
			Output:               "checked\n",
			DurationMs:           12,
			RequestMethod:        http.MethodPost,
			RequestHeaders:       "Authorization: [redacted]\nX-Hub-Signature-256: sha256=ab: cd\n",
			RequestBody:          []byte("{\"x\":1}\xff"),
			RequestBodySize:      100,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	calls, err := r.WebhookDestination().RecentCalls(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, call := range calls {
		messages = append(messages, call.Message)
	}
	if want := []string{"call 6", "call 5", "call 4", "call 3", "call 2"}; fmt.Sprint(messages) != fmt.Sprint(want) {
		t.Errorf("recent calls = %q, want %q", messages, want)
	}

	outcome, err := r.WebhookHandlerCall().Outcome(ctx, calls[0])
	if err != nil || outcome != model.WebhookHandlerCallOutcomeRejected {
		t.Errorf("outcome = %q, %v, want REJECTED", outcome, err)
	}
	request, err := r.WebhookHandlerCall().Request(ctx, calls[0])
	if err != nil {
		t.Fatal(err)
	}
	wantHeaders := []model.HTTPHeader{{Name: "Authorization", Value: "[redacted]"}, {Name: "X-Hub-Signature-256", Value: "sha256=ab: cd"}}
	var gotHeaders []model.HTTPHeader
	for _, header := range request.Headers {
		gotHeaders = append(gotHeaders, *header)
	}
	if fmt.Sprint(gotHeaders) != fmt.Sprint(wantHeaders) {
		t.Errorf("headers = %v, want %v", gotHeaders, wantHeaders)
	}
	if request.Body != "{\"x\":1}\uFFFD" || request.BodySize != 100 || request.Method != http.MethodPost {
		t.Errorf("request = %+v", request)
	}

	if _, err := r.Mutation().DeleteWebhookDestinations(ctx, []configuration.WebhookDestinationID{dest.ID}); err != nil {
		t.Fatal(err)
	}
	if calls, err := r.webhookHandlerCallQueries.FindWebhookHandlerCallsByDestinationID(ctx, dest.ID); err != nil || len(calls) != 0 {
		t.Errorf("calls left after the destination was deleted: %d, %v", len(calls), err)
	}
}

func TestDeleteWebhookDestinationDeletesHandlerArtifact(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	withHandler, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:       model.WebhookHandlerTypeJavascript,
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	withoutHandler, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "plain",
		MeshID:    meshID,
		InputName: "event",
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, withHandler.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := m.DeleteWebhookDestinations(ctx, []configuration.WebhookDestinationID{withHandler.ID, withoutHandler.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.webhookHandlerArtifactQueries.GetWebhookHandlerArtifact(ctx, handler.ArtifactID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("artifact still exists: %v", err)
	}
}

func TestWebhookHandlerCode(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")

	serverCtx := uploadServer(t, r)

	cases := []struct {
		name       string
		script     string
		wantScript bool
	}{
		{"small", `export function handle() {}`, true},
		{"large", "export function handle() {}\n//" + strings.Repeat("x", maxContentFieldSize), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The handler is committed before its code is downloaded, as
			// a request that makes a download URL is.
			ctx, commit, done, err := r.db.TransactionCtx(serverCtx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			dest, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
				Name:      tc.name,
				MeshID:    meshID,
				InputName: "event",
				Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
					Type:       model.WebhookHandlerTypeJavascript,
					CodeUpload: graphql.OmittableOf(codeUpload(t, r, tc.script)),
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			handler, err := r.WebhookDestination().Handler(ctx, dest)
			if err != nil {
				t.Fatal(err)
			}

			code, err := r.WebhookHandler().Code(ctx, handler)
			if err != nil {
				t.Fatal(err)
			}
			if code.Size != len(tc.script) {
				t.Errorf("code size = %d, want %d", code.Size, len(tc.script))
			}
			if want := fmt.Sprintf("%x", sha256.Sum256([]byte(tc.script))); code.SHA256 != want {
				t.Errorf("code sha256 = %s, want %s", code.SHA256, want)
			}

			gotScript, err := r.WebhookHandlerCode().Script(ctx, code)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantScript {
				if gotScript == nil || *gotScript != tc.script {
					t.Errorf("script = %v, want %q", gotScript, tc.script)
				}
			} else if gotScript != nil {
				t.Errorf("script = %q, want null", *gotScript)
			}

			// A large script is read from its download URL; a small one has
			// none.
			download, err := r.WebhookHandlerCode().DownloadURL(ctx, code)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantScript {
				if download != nil {
					t.Errorf("download URL = %q, want null", *download)
				}
				return
			}
			if download == nil {
				t.Fatal("download URL = null, want one")
			}
			if err := commit(); err != nil {
				t.Fatal(err)
			}
			resp, err := http.Get(*download)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(got) != tc.script {
				t.Errorf("the download holds %d bytes, want the script's %d", len(got), len(tc.script))
			}
		})
	}
}

// A handler's secrets are stored as a credential of its destination, apart
// from its config. Only their names are read back. An update changes them by
// name: a string sets one, null deletes one, and the others are kept. Omitting
// them keeps them all, null in place of the map removes them all, and deleting
// the handler or the destination deletes them.
func TestWebhookHandlerSecretsAreKeptApartFromConfig(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	secretsOf := func(dest *configuration.WebhookDestination) map[string]string {
		t.Helper()
		secrets, err := webhook.ReadSecrets(ctx, r.credentials, dest.ID.ExternalRepresentation())
		if err != nil {
			t.Fatal(err)
		}
		return secrets
	}
	readBack := func(dest *configuration.WebhookDestination) (any, []string) {
		t.Helper()
		handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, dest.ID)
		if err != nil {
			t.Fatal(err)
		}
		config, err := r.WebhookHandler().Config(ctx, handler)
		if err != nil {
			t.Fatal(err)
		}
		names, err := r.WebhookHandler().SecretNames(ctx, handler)
		if err != nil {
			t.Fatal(err)
		}
		return config, names
	}
	update := func(dest *configuration.WebhookDestination, input *model.WebhookHandlerUpdateInput) {
		t.Helper()
		if _, err := updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{Handler: graphql.OmittableOf(input)}); err != nil {
			t.Fatal(err)
		}
	}

	dest, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:       model.WebhookHandlerTypeJavascript,
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
			Config:     graphql.OmittableOf[any](map[string]any{"region": "eu"}),
			Secrets:    graphql.OmittableOf[any](map[string]any{"signing_key": "k1", "api_token": "t1"}),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	config, names := readBack(dest)
	if got := config.(map[string]string); len(got) != 1 || got["region"] != "eu" {
		t.Errorf("config = %v, want only region", got)
	}
	if strings.Join(names, ",") != "api_token,signing_key" {
		t.Errorf("secret names = %v", names)
	}
	if got := secretsOf(dest); got["signing_key"] != "k1" || got["api_token"] != "t1" {
		t.Errorf("secrets = %v", got)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Config: graphql.OmittableOf[any](map[string]any{"region": "us"})})
	if got := secretsOf(dest); len(got) != 2 {
		t.Errorf("secrets = %v after an update that left them out, want both kept", got)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](map[string]any{"signing_key": "k2"})})
	if got := secretsOf(dest); len(got) != 2 || got["signing_key"] != "k2" || got["api_token"] != "t1" {
		t.Errorf("secrets = %v, want the new signing key and the API token kept", got)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](map[string]any{"api_token": nil, "region_key": "r1"})})
	if got := secretsOf(dest); len(got) != 2 || got["signing_key"] != "k2" || got["region_key"] != "r1" {
		t.Errorf("secrets = %v, want the API token deleted, the region key added and the signing key kept", got)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](map[string]any{"signing_key": nil, "region_key": nil, "missing": nil})})
	if _, names := readBack(dest); len(names) != 0 {
		t.Errorf("secret names = %v after each was deleted, want none", names)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](map[string]any{"signing_key": "k2", "api_token": "t2"})})
	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](nil)})
	if _, names := readBack(dest); len(names) != 0 {
		t.Errorf("secret names = %v after null, want none", names)
	}

	update(dest, &model.WebhookHandlerUpdateInput{Secrets: graphql.OmittableOf[any](map[string]any{"signing_key": "k3"})})
	if _, err := updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf[*model.WebhookHandlerUpdateInput](nil),
	}); err != nil {
		t.Fatal(err)
	}
	if got := secretsOf(dest); len(got) != 0 {
		t.Errorf("secrets = %v after the handler was removed", got)
	}

	update(dest, &model.WebhookHandlerUpdateInput{
		Type:       graphql.OmittableOf(ptr(model.WebhookHandlerTypeJavascript)),
		CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
		Secrets:    graphql.OmittableOf[any](map[string]any{"signing_key": "k4", "unset": nil}),
	})
	if got := secretsOf(dest); len(got) != 1 || got["signing_key"] != "k4" {
		t.Errorf("secrets = %v on a handler added by an update, want only the signing key", got)
	}

	if _, err := updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
		Secrets: graphql.OmittableOf[any](map[string]any{"signing_key": 4}),
	})}); err == nil {
		t.Error("a secret that is neither a string nor null was accepted")
	}
	if _, err := m.DeleteWebhookDestinations(ctx, []configuration.WebhookDestinationID{dest.ID}); err != nil {
		t.Fatal(err)
	}
	if got := secretsOf(dest); len(got) != 0 {
		t.Errorf("secrets = %v after the destination was deleted", got)
	}
}

// A secret may have any name, including one the credential service gives a
// meaning of its own, such as refresh_token. It is stored, read back, listed
// and deleted like any other.
func TestAWebhookHandlerSecretMayHaveAnyName(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	dest, err := createWebhookDestinationIn(ctx, r, model.NewWebhookDestination{
		Name:      "oauth",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:       model.WebhookHandlerTypeJavascript,
			CodeUpload: graphql.OmittableOf(codeUpload(t, r, `export function handle() {}`)),
			Secrets:    graphql.OmittableOf[any](map[string]any{"refresh_token": "r1", "access_token": "a1"}),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := webhook.ReadSecrets(ctx, r.credentials, dest.ID.ExternalRepresentation())
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets) != 2 || secrets["refresh_token"] != "r1" || secrets["access_token"] != "a1" {
		t.Errorf("secrets = %v, want both read back", secrets)
	}

	if _, err := updateWebhookDestinationIn(ctx, r, dest.ID, model.UpdateWebhookDestination{Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
		Secrets: graphql.OmittableOf[any](map[string]any{"refresh_token": nil}),
	})}); err != nil {
		t.Fatal(err)
	}
	handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, dest.ID)
	if err != nil {
		t.Fatal(err)
	}
	names, err := r.WebhookHandler().SecretNames(ctx, handler)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "access_token" {
		t.Errorf("secret names = %v after refresh_token was deleted, want access_token", names)
	}
}
