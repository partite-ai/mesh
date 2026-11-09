package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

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
		Secrets: map[credential.SecretRole][]byte{"signing_key": []byte("k")},
	}); err != nil {
		t.Fatal(err)
	}
	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { webhookRuntime.Close(ctx) })

	r := &WebhookDestinationResolver{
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
				HandlerArtifactSHA256: webhook.CodeSHA256(code),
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
