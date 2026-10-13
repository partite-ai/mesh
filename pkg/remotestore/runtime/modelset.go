package runtime

import (
	"context"
	"fmt"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// rulesOf turns the rules the cloud sent into rules the registry reads, with
// each provider's secrets from credentials. A rule whose provider type this
// runtime does not know keeps its place with Err set, so only the requests
// that match it fail.
func rulesOf(ctx context.Context, credentials credential.Service, wire []*remotestore.ModelSelectionRule) ([]provider.Rule, error) {
	out := make([]provider.Rule, 0, len(wire))
	for _, rule := range wire {
		providerType, err := model.ParseProviderType(rule.ProviderType)
		if err != nil {
			err = fmt.Errorf("model selection rule: %w; update the runtime or change the rule", err)
		}
		tags := make([]provider.MatchTag, 0, len(rule.MatchTags))
		for name, value := range rule.MatchTags {
			tags = append(tags, provider.MatchTag{Name: name, Value: value})
		}
		providerConfig, secretsErr := provider.ConfigWithSecrets(ctx, credentials, rule.ProviderID, rule.ProviderConfig)
		if secretsErr != nil {
			return nil, secretsErr
		}
		var complexity optional.Optional[model.Complexity]
		if rule.Complexity.HasValue() {
			complexity = optional.Of(rule.Complexity.Value().ToModelComplexity())
		}
		out = append(out, provider.Rule{
			Complexity:     complexity,
			MatchTags:      tags,
			ProviderType:   providerType,
			ProviderConfig: providerConfig,
			ProfileConfig:  rule.ProfileConfig,
			Err:            err,
		})
	}
	return out, nil
}
