package runtime

import (
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// ModelSetRulesOf turns model set rule rows into rules. Tags keep their order
// and their duplicates; every entry must match.
func ModelSetRulesOf(rows []*configuration.ModelSetRule) []provider.Rule {
	out := make([]provider.Rule, 0, len(rows))
	for _, row := range rows {
		tags := make([]provider.MatchTag, 0, len(row.MatchTags))
		for _, t := range row.MatchTags {
			tags = append(tags, provider.MatchTag{Name: t.Name, Value: t.Value})
		}
		out = append(out, provider.Rule{
			Complexity:     row.Complexity,
			MatchTags:      tags,
			ProviderID:     row.ModelProviderID.ExternalRepresentation(),
			ProviderType:   row.ModelProviderType,
			ProviderConfig: row.ModelProviderConfig,
			ProfileConfig:  row.ModelProfileConfig,
		})
	}
	return out
}
