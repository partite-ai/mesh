package fireworks

import (
	"context"
	"fmt"
	"slices"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

const (
	defaultAPIBase       = "https://api.fireworks.ai"
	defaultInferenceBase = "https://api.fireworks.ai/inference/v1"
)

// fireworksProvider speaks the chat completions protocol at the inference
// base and lists models through the Fireworks accounts API.
type fireworksProvider struct {
	apiBase       string
	inferenceBase string
}

var _ provider.Provider[*ModelProviderConfig] = fireworksProvider{}

func init() {
	provider.Register(fireworksProvider{apiBase: defaultAPIBase, inferenceBase: defaultInferenceBase})
}

var acceptedEfforts = []model.ReasoningEffort{"low", "medium", "high"}

func (fireworksProvider) Type() model.ProviderType { return model.ProviderTypeFireworks }
func (fireworksProvider) SupportedParameters() []model.Parameter {
	return openaicompatible.ChatParameters
}

func (fireworksProvider) ValidateProfile(profile *model.ProfileConfig) error {
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("Fireworks does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	return nil
}

func (p fireworksProvider) NewModel(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return openaicompatible.NewChatModel(p.inferenceBase, apiKey, nil, true, profile, options), nil
}
