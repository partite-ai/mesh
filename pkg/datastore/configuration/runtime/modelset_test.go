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

func TestARowBecomesARuleWithEveryField(t *testing.T) {
	rows := []*configuration.ModelSetRule{{
		Complexity:          optional.Of(model.ComplexityHigh),
		MatchTags:           []*common.Tag{{Name: "env", Value: "a"}, {Name: "env", Value: "b"}},
		ModelProviderType:   configuration.ModelProviderTypeOpenAI,
		ModelProviderConfig: json.RawMessage(`{"apiKey":"k"}`),
		ModelProfileConfig:  json.RawMessage(`{"model":"o3"}`),
	}}
	got := rulesOf(rows)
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
