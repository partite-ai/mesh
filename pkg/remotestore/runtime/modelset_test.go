package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestAWireRuleBecomesARuleWithEveryField(t *testing.T) {
	rules := rulesOf([]*remotestore.ModelSelectionRule{{
		Complexity:     optional.Of(remotestore.ModelComplexityType("high")),
		MatchTags:      map[string]string{"env": "a"},
		ProviderType:   "openai_compatible",
		ProviderConfig: json.RawMessage(`{"url":"http://x"}`),
		ProfileConfig:  json.RawMessage(`{"model":"m"}`),
	}})
	r := rules[0]
	if r.Err != nil || r.ProviderType != model.ProviderTypeOpenAICompatible || r.Complexity.Value() != model.ComplexityHigh ||
		len(r.MatchTags) != 1 || r.MatchTags[0].Name != "env" || string(r.ProfileConfig) != `{"model":"m"}` {
		t.Fatalf("got %+v", r)
	}
}

// TestAnUnknownWireTypeFailsOnlyTheRequestsThatMatchIt feeds a rule with a
// provider type this runtime does not know, followed by a rule it does. The
// conversion keeps both, so the mesh still builds. A request that matches
// the first rule fails with an error that names the type. The second rule
// converts with no error; that the rule set serves it is checked in the
// provider package against a fake registry, because a real vendor model
// would call the network.
func TestAnUnknownWireTypeFailsOnlyTheRequestsThatMatchIt(t *testing.T) {
	rules := rulesOf([]*remotestore.ModelSelectionRule{
		{Complexity: optional.Of(remotestore.ModelComplexityType("high")), ProviderType: "bedrock"},
		{ProviderType: "anthropic", ProviderConfig: json.RawMessage(`{"apiKey":"k"}`), ProfileConfig: json.RawMessage(`{"model":"m"}`)},
	})
	if len(rules) != 2 || rules[1].Err != nil || rules[1].ProviderType != model.ProviderTypeAnthropic {
		t.Fatalf("got %+v", rules)
	}
	set := provider.NewRuleSet(rules)
	_, err := set.ModelFor(context.Background(), model.ComplexityHigh, nil).CountTokens(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `"bedrock"`) {
		t.Fatalf("high should fail and name the type; got %v", err)
	}
}
