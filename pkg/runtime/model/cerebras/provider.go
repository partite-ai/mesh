package cerebras

import (
	"context"
	"fmt"
	"slices"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

const defaultBase = "https://api.cerebras.ai/v1"

// cerebrasProvider speaks the chat completions protocol. Cerebras documents
// no top_k, so the provider omits that parameter.
type cerebrasProvider struct {
	base string
}

var _ provider.Provider[*ModelProviderConfig] = cerebrasProvider{}

func init() {
	provider.Register(cerebrasProvider{base: defaultBase})
}

var supportedParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterReasoningEffort,
}

var acceptedEfforts = []model.ReasoningEffort{"none", "low", "medium", "high"}

func (cerebrasProvider) Type() model.ProviderType               { return model.ProviderTypeCerebras }
func (cerebrasProvider) SupportedParameters() []model.Parameter { return supportedParameters }

func (cerebrasProvider) ValidateProfile(profile *model.ProfileConfig) error {
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("Cerebras does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	return nil
}

func (p cerebrasProvider) NewModel(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return openaicompatible.NewChatModel(p.base, apiKey, nil, false, profile, options), nil
}

func (p cerebrasProvider) ListModels(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return openaicompatible.ListChatModels(ctx, p.base, apiKey, nil)
}
