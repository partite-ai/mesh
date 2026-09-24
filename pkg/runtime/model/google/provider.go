package google

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

type googleProvider struct{}

var (
	_ provider.Provider[*ModelProviderConfig]          = googleProvider{}
	_ provider.EmbeddingProvider[*ModelProviderConfig] = googleProvider{}
)

func init() {
	provider.Register[*ModelProviderConfig](googleProvider{})
	provider.RegisterEmbedding[*ModelProviderConfig](googleProvider{})
}

var supportedParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterTopK,
	model.ParameterThinkingBudgetTokens,
}

func (googleProvider) Type() model.ProviderType               { return model.ProviderTypeGoogleGenAI }
func (googleProvider) SupportedParameters() []model.Parameter { return supportedParameters }
func (googleProvider) SecretFields() []string {
	return []string{"gemini.apiKey", "vertex.serviceAccountKey"}
}
func (googleProvider) ValidateProfile(*model.ProfileConfig) error { return nil }

func (googleProvider) NewModel(ctx context.Context, c *ModelProviderConfig, profile *model.ProfileConfig) (model.Model, error) {
	return newModel(ctx, c, profile)
}

func (googleProvider) NewEmbedder(ctx context.Context, c *ModelProviderConfig, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return newEmbedder(ctx, c, profile)
}

// list reads every model of the backend and keeps those that support the
// action. The API names models "models/<id>"; the profile holds "<id>".
func list(ctx context.Context, c *ModelProviderConfig, action string) ([]provider.ModelInfo, error) {
	client, err := newClient(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []provider.ModelInfo
	for m, err := range client.Models.All(ctx) {
		if err != nil {
			return nil, fmt.Errorf("list Google models: %w", err)
		}
		if !slices.Contains(m.SupportedActions, action) {
			continue
		}
		id := strings.TrimPrefix(m.Name, "models/")
		name := m.DisplayName
		if name == "" {
			name = id
		}
		out = append(out, provider.ModelInfo{ID: id, DisplayName: name})
	}
	return out, nil
}

func (googleProvider) ListModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ModelInfo, error) {
	return list(ctx, c, "generateContent")
}

func (googleProvider) ListEmbeddingModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ModelInfo, error) {
	return list(ctx, c, "embedContent")
}
