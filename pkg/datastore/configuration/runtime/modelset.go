package runtime

import (
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// NewModelSet returns the model set of a mesh over its rules, in order.
func NewModelSet(rules []*configuration.ModelSetRule) model.Set {
	return provider.NewRuleSet(rulesOf(rules))
}

// rulesOf turns the rows into rules. Tags keep their order and their
// duplicates; every entry must match.
func rulesOf(rows []*configuration.ModelSetRule) []provider.Rule {
	out := make([]provider.Rule, 0, len(rows))
	for _, row := range rows {
		tags := make([]provider.MatchTag, 0, len(row.MatchTags))
		for _, t := range row.MatchTags {
			tags = append(tags, provider.MatchTag{Name: t.Name, Value: t.Value})
		}
		out = append(out, provider.Rule{
			Complexity:     row.Complexity,
			MatchTags:      tags,
			ProviderType:   row.ModelProviderType,
			ProviderConfig: row.ModelProviderConfig,
			ProfileConfig:  row.ModelProfileConfig,
		})
	}
	return out
}
