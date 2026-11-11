package runtime

import (
	"encoding/json"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// The rule names its provider, whose secrets are read when a request matches
// it, and keeps the stored config as it is.
func TestARowBecomesARuleWithEveryField(t *testing.T) {
	providerID := configuration.ModelProviderID(7)
	rows := []*configuration.ModelSetRule{{
		Complexity:          optional.Of(model.ComplexityHigh),
		MatchTags:           []*common.Tag{{Name: "env", Value: "a"}, {Name: "env", Value: "b"}},
		ModelProviderType:   configuration.ModelProviderTypeOpenAI,
		ModelProviderID:     providerID,
		ModelProviderConfig: json.RawMessage(`{}`),
		ModelProfileConfig:  json.RawMessage(`{"model":"o3"}`),
	}}
	got := ModelSetRulesOf(rows)
	want := provider.Rule{
		Complexity:     optional.Of(model.ComplexityHigh),
		MatchTags:      []provider.MatchTag{{Name: "env", Value: "a"}, {Name: "env", Value: "b"}},
		ProviderID:     providerID.ExternalRepresentation(),
		ProviderType:   model.ProviderTypeOpenAI,
		ProviderConfig: json.RawMessage(`{}`),
		ProfileConfig:  json.RawMessage(`{"model":"o3"}`),
	}
	if len(got) != 1 || got[0].Complexity != want.Complexity || got[0].ProviderType != want.ProviderType ||
		got[0].ProviderID != want.ProviderID ||
		len(got[0].MatchTags) != 2 || got[0].MatchTags[1] != want.MatchTags[1] ||
		string(got[0].ProviderConfig) != string(want.ProviderConfig) || string(got[0].ProfileConfig) != string(want.ProfileConfig) {
		t.Fatalf("got %+v", got[0])
	}
}
