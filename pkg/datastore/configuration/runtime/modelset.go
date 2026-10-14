package runtime

import (
	"context"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// NewModelSet returns the model set of a mesh over its rules, in order. Each
// rule's provider config gets the provider's secrets from credentials.
func NewModelSet(ctx context.Context, credentials credential.Service, rules []*configuration.ModelSetRule) (model.Set, error) {
	converted, err := rulesOf(ctx, credentials, rules)
	if err != nil {
		return nil, err
	}
	return provider.NewRuleSet(converted), nil
}

// rulesOf turns the rows into rules. Tags keep their order and their
// duplicates; every entry must match.
func rulesOf(ctx context.Context, credentials credential.Service, rows []*configuration.ModelSetRule) ([]provider.Rule, error) {
	out := make([]provider.Rule, 0, len(rows))
	for _, row := range rows {
		tags := make([]provider.MatchTag, 0, len(row.MatchTags))
		for _, t := range row.MatchTags {
			tags = append(tags, provider.MatchTag{Name: t.Name, Value: t.Value})
		}
		providerConfig, err := provider.ConfigWithSecrets(ctx, credentials, row.ModelProviderID.ExternalRepresentation(), row.ModelProviderConfig)
		if err != nil {
			return nil, err
		}
		out = append(out, provider.Rule{
			Complexity:     row.Complexity,
			MatchTags:      tags,
			ProviderType:   row.ModelProviderType,
			ProviderConfig: providerConfig,
			ProfileConfig:  row.ModelProfileConfig,
		})
	}
	return out, nil
}
