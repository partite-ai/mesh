package openaicompatible

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// genericProvider serves any service that speaks the chat completions
// protocol at a URL the user gives. It passes every protocol parameter
// through and accepts any reasoning effort string.
type genericProvider struct{}

var (
	_ provider.Provider[*ModelProviderConfig] = genericProvider{}
	_ provider.EndpointConfig                 = (*ModelProviderConfig)(nil)
)

func init() {
	provider.Register(genericProvider{})
}

func (genericProvider) Type() model.ProviderType                   { return model.ProviderTypeOpenAICompatible }
func (genericProvider) SupportedParameters() []model.Parameter     { return ChatParameters }
func (genericProvider) SecretFields() []string                     { return []string{"apiToken"} }
func (genericProvider) ValidateProfile(*model.ProfileConfig) error { return nil }

func (genericProvider) NewModel(_ context.Context, c *ModelProviderConfig, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	return NewChatModel(c.URL, c.token(), c.httpClient, true, profile, options), nil
}

func (genericProvider) ListModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ProviderModel, error) {
	return ListChatModels(ctx, c.URL, c.token(), c.httpClient)
}
