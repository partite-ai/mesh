package graph

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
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

	ctx := context.Background()
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{CallTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })
	r.webhookRuntime = webhookRuntime
	return r
}

func scriptUpload(source string) *graphql.Upload {
	return &graphql.Upload{File: strings.NewReader(source), Size: int64(len(source))}
}

func TestWebhookHandlerLifecycle(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	dest, err := m.CreateWebhookDestination(ctx, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type:   model.WebhookHandlerTypeJavascript,
			Code:   *scriptUpload(`export function handle() {}`),
			Config: graphql.OmittableOf[any](map[string]any{"secret": "s"}),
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
	_, err = m.UpdateWebhookDestination(ctx, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			Code: graphql.OmittableOf(scriptUpload(`export function handle() { return; }`)),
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

	// A type change without code is refused.
	wasmComponent := model.WebhookHandlerTypeWasmComponent
	_, err = m.UpdateWebhookDestination(ctx, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			Type: graphql.OmittableOf(&wasmComponent),
		}),
	})
	if err == nil {
		t.Error("type change without code was accepted")
	}

	// Code that does not load is refused.
	_, err = m.UpdateWebhookDestination(ctx, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			Code: graphql.OmittableOf(scriptUpload(`export function handle( {`)),
		}),
	})
	if err == nil {
		t.Error("script with a syntax error was accepted")
	}

	// A script over the size limit is refused.
	big := "export function handle() {}\n//" + strings.Repeat("x", webhook.WebhookHandlerMaxScriptSizeBytes)
	_, err = m.UpdateWebhookDestination(ctx, dest.ID, model.UpdateWebhookDestination{
		Handler: graphql.OmittableOf(&model.WebhookHandlerUpdateInput{
			Code: graphql.OmittableOf(scriptUpload(big)),
		}),
	})
	if err == nil {
		t.Error("script over the size limit was accepted")
	}

	// A null handler removes the handler and its artifact.
	_, err = m.UpdateWebhookDestination(ctx, dest.ID, model.UpdateWebhookDestination{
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

func TestDeleteWebhookDestinationDeletesHandlerArtifact(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	withHandler, err := m.CreateWebhookDestination(ctx, model.NewWebhookDestination{
		Name:      "github",
		MeshID:    meshID,
		InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{
			Type: model.WebhookHandlerTypeJavascript,
			Code: *scriptUpload(`export function handle() {}`),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	withoutHandler, err := m.CreateWebhookDestination(ctx, model.NewWebhookDestination{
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
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	component, err := os.ReadFile("../webhook/testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	script := `export function handle() {}`
	cases := []struct {
		name       string
		handler    *model.WebhookHandlerCreateInput
		code       []byte
		wantScript bool
	}{
		{"javascript", &model.WebhookHandlerCreateInput{Type: model.WebhookHandlerTypeJavascript, Code: *scriptUpload(script)}, []byte(script), true},
		{"wasm-component", &model.WebhookHandlerCreateInput{Type: model.WebhookHandlerTypeWasmComponent, Code: graphql.Upload{File: bytes.NewReader(component), Size: int64(len(component))}}, component, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dest, err := m.CreateWebhookDestination(ctx, model.NewWebhookDestination{
				Name:      tc.name,
				MeshID:    meshID,
				InputName: "event",
				Handler:   graphql.OmittableOf(tc.handler),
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
			if code.Size != len(tc.code) {
				t.Errorf("code size = %d, want %d", code.Size, len(tc.code))
			}
			if want := webhook.CodeSHA256(tc.code); code.SHA256 != want {
				t.Errorf("code sha256 = %s, want %s", code.SHA256, want)
			}

			gotScript, err := r.WebhookHandlerCode().Script(ctx, code)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantScript {
				if gotScript == nil || *gotScript != script {
					t.Errorf("script = %v, want %q", gotScript, script)
				}
			} else if gotScript != nil {
				t.Errorf("script = %q, want null", *gotScript)
			}
		})
	}
}
