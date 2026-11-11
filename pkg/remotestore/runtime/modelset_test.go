package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// The rule names its provider, whose secrets are read when a request matches
// it, and keeps the config the cloud sent as it is.
func TestAWireRuleBecomesARuleWithEveryField(t *testing.T) {
	rules := rulesOf([]*remotestore.ModelSelectionRule{{
		Complexity:     optional.Of(remotestore.ModelComplexityType("high")),
		MatchTags:      map[string]string{"env": "a"},
		ProviderType:   "openai_compatible",
		ProviderID:     "mprv_1",
		ProviderConfig: json.RawMessage(`{"url":"http://x"}`),
		ProfileConfig:  json.RawMessage(`{"model":"m"}`),
	}})
	r := rules[0]
	if r.Err != nil || r.ProviderType != model.ProviderTypeOpenAICompatible || r.Complexity.Value() != model.ComplexityHigh ||
		len(r.MatchTags) != 1 || r.MatchTags[0].Name != "env" || string(r.ProfileConfig) != `{"model":"m"}` ||
		r.ProviderID != "mprv_1" || string(r.ProviderConfig) != `{"url":"http://x"}` {
		t.Fatalf("got %+v, provider config %s", r, r.ProviderConfig)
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
		{Complexity: optional.Of(remotestore.ModelComplexityType("high")), ProviderType: "no-such-provider"},
		{ProviderType: "anthropic", ProviderConfig: json.RawMessage(`{"apiKey":"k"}`), ProfileConfig: json.RawMessage(`{"model":"m"}`)},
	})
	if len(rules) != 2 || rules[1].Err != nil || rules[1].ProviderType != model.ProviderTypeAnthropic {
		t.Fatalf("got %+v", rules)
	}
	set := provider.NewRuleSet(credential.NewStoreService(credential.NewMemoryStore(), nil), rules)
	_, err := set.ModelFor(context.Background(), model.ComplexityHigh, nil).CountTokens(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `"no-such-provider"`) {
		t.Fatalf("high should fail and name the type; got %v", err)
	}
}
