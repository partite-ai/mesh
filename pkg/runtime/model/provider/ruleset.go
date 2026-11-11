package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// A MatchTag is one tag a rule requires. Every entry must match, so two
// entries with one name and two values never match.
type MatchTag struct {
	Name  string
	Value string
}

// A Rule is one entry of a model set: what it matches and the model it
// selects. It carries the stored JSON of both configs. The provider's
// secrets are read for the model provider with ProviderID when a request
// matches the rule; a rule with no ProviderID has no secrets. Err is
// set when the source of the rule could not read it, for example a provider
// type this runtime does not know; the rule still matches, and the request
// that matches it fails with Err, so the other rules keep serving.
type Rule struct {
	Complexity     optional.Optional[model.Complexity]
	MatchTags      []MatchTag
	ProviderID     string
	ProviderType   model.ProviderType
	ProviderConfig json.RawMessage
	ProfileConfig  json.RawMessage
	Err            error
}

type ruleSet struct {
	registry    *Registry
	credentials credential.Service
	rules       []Rule
}

// NewRuleSet returns a model.Set over rules, in order. The first rule whose
// complexity and tags match wins. A rule with no complexity and no tags
// matches every request. The secrets of a rule's provider are read from
// credentials when a request matches it.
func NewRuleSet(credentials credential.Service, rules []Rule) model.Set {
	return NewRuleSetIn(Default, credentials, rules)
}

func NewRuleSetIn(r *Registry, credentials credential.Service, rules []Rule) model.Set {
	return &ruleSet{registry: r, credentials: credentials, rules: rules}
}

func (s *ruleSet) ModelFor(ctx context.Context, complexity model.Complexity, tags map[string]string) model.Model {
	for _, rule := range s.rules {
		if rule.Complexity.HasValue() && rule.Complexity.Value() != complexity {
			continue
		}
		if !tagsMatch(rule.MatchTags, tags) {
			continue
		}
		if rule.Err != nil {
			return &errorModel{e: rule.Err}
		}
		var profile model.ProfileConfig
		if err := json.Unmarshal(rule.ProfileConfig, &profile); err != nil {
			return &errorModel{e: fmt.Errorf("read profile config: %w", err)}
		}
		var secrets Secrets = GivenSecrets(nil)
		if rule.ProviderID != "" {
			secrets = StoredSecrets(s.credentials, rule.ProviderID)
		}
		m, err := s.registry.NewModel(ctx, rule.ProviderType, rule.ProviderConfig, secrets, &profile)
		if err != nil {
			return &errorModel{e: err}
		}
		return m
	}
	return &errorModel{e: fmt.Errorf("no model set rule matches complexity %v", complexity)}
}

func tagsMatch(required []MatchTag, tags map[string]string) bool {
	for _, t := range required {
		if val, ok := tags[t.Name]; !ok || val != t.Value {
			return false
		}
	}
	return true
}

// errorModel is what ModelFor returns when it cannot build a model. Its
// methods return the error, because ModelFor itself cannot.
type errorModel struct {
	model.RendersAllResourceContent
	e error
}

func (e *errorModel) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, e.e
}

func (e *errorModel) HandleRequest(context.Context, *model.Request) ([]model.ModelResponsePart, error) {
	return nil, e.e
}
