package openaicompatible

import (
	"context"
	"errors"

	"github.com/partite-ai/mesh/pkg/credential"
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
func (genericProvider) ValidateProfile(*model.ProfileConfig) error { return nil }

func (genericProvider) NewModel(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	token, err := apiToken(ctx, secrets)
	if err != nil {
		return nil, err
	}
	return NewChatModel(c.URL, token, c.httpClient, true, profile, options), nil
}

func (genericProvider) ListModels(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	token, err := apiToken(ctx, secrets)
	if err != nil {
		return nil, err
	}
	return ListChatModels(ctx, c.URL, token, c.httpClient)
}

// apiToken reads the bearer token, or "" when none is set.
func apiToken(ctx context.Context, secrets provider.Secrets) (string, error) {
	token, err := provider.ReadSecret(ctx, secrets, APITokenSecret)
	if errors.Is(err, credential.ErrNotFound) {
		return "", nil
	}
	return token, err
}
