package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/webhook"
)

// describedKeys records the credentials a test reads.
type describedKeys struct {
	credential.Service
	keys []credential.Key
}

func (d *describedKeys) Describe(ctx context.Context, key credential.Key) (*credential.Description, error) {
	d.keys = append(d.keys, key)
	return d.Service.Describe(ctx, key)
}

// A destination is fetched by its external ID, and its handler's secrets are
// read under the destination's own ID, which the cloud sends with it.
func TestAWebhookHandlersSecretsAreReadUnderItsDestinationsID(t *testing.T) {
	ctx := context.Background()
	code := []byte(`export function handle() {}`)
	credentials := &describedKeys{Service: credential.NewStoreService(credential.NewMemoryStore(), nil)}
	if err := credentials.Put(ctx, webhook.SecretsCredentialKey("cwhd_1"), &credential.Credential{
		Method:  webhook.SecretsCredentialMethod,
		Secrets: map[credential.SecretRole][]byte{webhook.SecretRolePrefix + "signing_key": []byte("k")},
	}); err != nil {
		t.Fatal(err)
	}
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })

	r := &WebhookDestinationResolver{
		artifacts:      testArtifacts(t),
		credentials:    credentials,
		webhookRuntime: webhookRuntime,
		rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/remotestore/configuration/webhook_handler_artifacts/cwha_1/bytes" {
				w.Write(code)
				return
			}
			_ = json.NewEncoder(w).Encode(remotestore.WebhookInfo{
				DestinationID:         "cwhd_1",
				MeshID:                "cmsh_1",
				InputName:             "ask",
				HandlerType:           "javascript",
				HandlerArtifactID:     "cwha_1",
				HandlerArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(code)),
			})
		}),
	}
	if _, _, err := r.ResolveWebhookDestination(ctx, "external-1"); err != nil {
		t.Fatalf("ResolveWebhookDestination: %v", err)
	}
	if len(credentials.keys) != 1 || credentials.keys[0] != webhook.SecretsCredentialKey("cwhd_1") {
		t.Errorf("read credentials %v, want the secrets of cwhd_1", credentials.keys)
	}
}

// A handler's code is downloaded when a request first needs it, and once for
// every resolution of the destination after that.
func TestAWebhookHandlersCodeIsDownloadedOnce(t *testing.T) {
	ctx := context.Background()
	code := []byte(`export function handle(request) {}`)
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })

	var downloads atomic.Int32
	r := &WebhookDestinationResolver{
		artifacts:      testArtifacts(t),
		credentials:    credential.NewStoreService(credential.NewMemoryStore(), nil),
		webhookRuntime: webhookRuntime,
		webhookLimiter: webhook.NewMemoryBudget(1024),
		rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/remotestore/configuration/webhook_handler_artifacts/cwha_1/bytes" {
				downloads.Add(1)
				w.Write(code)
				return
			}
			_ = json.NewEncoder(w).Encode(remotestore.WebhookInfo{
				DestinationID:         "cwhd_1",
				MeshID:                "cmsh_1",
				InputName:             "ask",
				HandlerType:           "javascript",
				HandlerArtifactID:     "cwha_1",
				HandlerArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(code)),
			})
		}),
	}

	for i := range 2 {
		_, handler, err := r.ResolveWebhookDestination(ctx, "external-1")
		if err != nil {
			t.Fatalf("ResolveWebhookDestination: %v", err)
		}
		if i == 0 && downloads.Load() != 0 {
			t.Fatalf("resolving the destination downloaded the code")
		}
		rec := httptest.NewRecorder()
		baseurl.BaseURLMiddleware(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler.HandleRequest(w, r, func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
				return nil, "req-1", nil
			})
		})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
	}
	if got := downloads.Load(); got != 1 {
		t.Errorf("the code was downloaded %d times, want once", got)
	}
}

// A call on a mesh whose configuration is in the cloud is logged, since the
// cloud has no record of it, with credentials redacted.
func TestAWebhookHandlerCallIsLogged(t *testing.T) {
	ctx := context.Background()
	code := []byte(`export function handle() { console.log("seen"); }`)
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })
	r := &WebhookDestinationResolver{
		artifacts:      testArtifacts(t),
		credentials:    credential.NewStoreService(credential.NewMemoryStore(), nil),
		webhookRuntime: webhookRuntime,
		webhookLimiter: webhook.NewMemoryBudget(1024),
		rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/remotestore/configuration/webhook_handler_artifacts/cwha_1/bytes" {
				w.Write(code)
				return
			}
			_ = json.NewEncoder(w).Encode(remotestore.WebhookInfo{
				DestinationID:         "cwhd_1",
				MeshID:                "cmsh_1",
				InputName:             "ask",
				HandlerType:           "javascript",
				HandlerArtifactID:     "cwha_1",
				HandlerArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(code)),
			})
		}),
	}
	_, handler, err := r.ResolveWebhookDestination(ctx, "external-1")
	if err != nil {
		t.Fatal(err)
	}

	var logs strings.Builder
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"event":"push"}`))
	req.Header.Set("Authorization", "Bearer s3cret")
	req = req.WithContext(log.WithLogger(ctx, slog.New(slog.NewTextHandler(&logs, nil))))
	baseurl.BaseURLMiddleware(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.HandleRequest(w, r, func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
			return nil, "req-1", nil
		})
	})).ServeHTTP(httptest.NewRecorder(), req)

	var line string
	for l := range strings.Lines(logs.String()) {
		if strings.Contains(l, `msg="webhook handler call"`) {
			line = l
		}
	}
	for _, want := range []string{"webhookDestinationID=cwhd_1", "outcome=accepted", "status=200", "output=", "seen", `Authorization: [redacted]`, `{\"event\":\"push\"}`, "request.bodySize=16"} {
		if !strings.Contains(line, want) {
			t.Errorf("logged call %q lacks %q", line, want)
		}
	}
	if strings.Contains(logs.String(), "s3cret") {
		t.Error("the log has the Authorization header's value")
	}
}
