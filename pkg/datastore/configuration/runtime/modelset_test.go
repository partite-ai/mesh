package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// The rule's provider config has the provider's stored secrets back in it.
func TestARowBecomesARuleWithEveryField(t *testing.T) {
	ctx := context.Background()
	providerID := configuration.ModelProviderID(7)
	credentials := credential.NewStoreService(credential.NewMemoryStore(), nil)
	err := credentials.Put(ctx, provider.CredentialKey(providerID.ExternalRepresentation()), &credential.Credential{
		Method:  provider.CredentialMethod,
		Secrets: map[credential.SecretRole][]byte{"apiKey": []byte("k")},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := []*configuration.ModelSetRule{{
		Complexity:          optional.Of(model.ComplexityHigh),
		MatchTags:           []*common.Tag{{Name: "env", Value: "a"}, {Name: "env", Value: "b"}},
		ModelProviderType:   configuration.ModelProviderTypeOpenAI,
		ModelProviderID:     providerID,
		ModelProviderConfig: json.RawMessage(`{}`),
		ModelProfileConfig:  json.RawMessage(`{"model":"o3"}`),
	}}
	got, err := rulesOf(ctx, credentials, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := provider.Rule{
		Complexity:     optional.Of(model.ComplexityHigh),
		MatchTags:      []provider.MatchTag{{Name: "env", Value: "a"}, {Name: "env", Value: "b"}},
		ProviderType:   model.ProviderTypeOpenAI,
		ProviderConfig: json.RawMessage(`{"apiKey":"k"}`),
		ProfileConfig:  json.RawMessage(`{"model":"o3"}`),
	}
	if len(got) != 1 || got[0].Complexity != want.Complexity || got[0].ProviderType != want.ProviderType ||
		len(got[0].MatchTags) != 2 || got[0].MatchTags[1] != want.MatchTags[1] ||
		string(got[0].ProviderConfig) != string(want.ProviderConfig) || string(got[0].ProfileConfig) != string(want.ProfileConfig) {
		t.Fatalf("got %+v", got[0])
	}
}
