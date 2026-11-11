package bedrock

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

var (
	_ provider.Provider[*ModelProviderConfig]          = bedrockProvider{}
	_ provider.EmbeddingProvider[*ModelProviderConfig] = bedrockProvider{}
)

func init() {
	provider.Register(bedrockProvider{})
	provider.RegisterEmbedding(bedrockProvider{})
}

func (bedrockProvider) Type() model.ProviderType { return model.ProviderTypeBedrock }
func (bedrockProvider) SupportedParameters() []model.Parameter {
	return anthropic.SupportedParameters()
}

// ValidateProfile applies the rules of the API family of the model. An
// application inference profile ARN passes, because its family is known only
// after a call to AWS. NewModel applies the rules to it after that call.
func (bedrockProvider) ValidateProfile(profile *model.ProfileConfig) error {
	id := profile.Model
	if isApplicationProfileARN(id) {
		return nil
	}
	baseModelID, err := staticResolve(id)
	if err != nil {
		return err
	}
	return validateFor(profile, baseModelID)
}

// validateFor applies the profile rules of the family of the base model.
func validateFor(profile *model.ProfileConfig, baseModelID string) error {
	switch f := familyOf(baseModelID); {
	case f == familyClaude:
		return anthropic.RulesFor(anthropicModelID(baseModelID)).Validate(profile)
	case f.embeds():
		return fmt.Errorf("%s is an embedding model", profile.Model)
	}
	return validateConverseProfile(profile)
}

func validateConverseProfile(profile *model.ProfileConfig) error {
	for _, parameter := range profile.SetParameters() {
		if !slices.Contains(converseParameters, parameter) {
			return fmt.Errorf("%s on Amazon Bedrock does not accept %s", profile.Model, parameter)
		}
	}
	return nil
}

func (p bedrockProvider) NewModel(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	creds, err := readCredentials(ctx, c, secrets)
	if err != nil {
		return nil, err
	}
	baseModelID, err := p.resolve(ctx, creds, profile.Model)
	if err != nil {
		return nil, err
	}
	if err := validateFor(profile, baseModelID); err != nil {
		return nil, err
	}
	if options.CostProvider != nil {
		options.CostProvider = pricedAs{CostProvider: options.CostProvider, baseModelID: baseModelID}
	}
	if familyOf(baseModelID) == familyClaude {
		return newClaudeModel(p.anthropicClient(creds), profile, options, baseModelID), nil
	}
	return &converseModel{
		client:  p.runtimeClient(creds),
		profile: profile,
		options: options,
		// Converse takes an image in a tool result only from Amazon Nova and
		// Claude, and Claude is served through the Anthropic API.
		takesImagesInToolResults: strings.HasPrefix(withoutGeoPrefix(baseModelID), "amazon.nova"),
	}, nil
}

// pricedAs prices a request by the base model ID. An application inference
// profile ARN has no price of its own.
type pricedAs struct {
	model.CostProvider
	baseModelID string
}

func (p pricedAs) CalculateCost(ctx context.Context, input model.CostInput) (*model.CostBreakdown, error) {
	input.RequestedModel = p.baseModelID
	return p.CostProvider.CalculateCost(ctx, input)
}

func (bedrockProvider) SupportedEmbeddingParameters() []model.EmbeddingParameter {
	return []model.EmbeddingParameter{model.EmbeddingParameterTaskType}
}

func (p bedrockProvider) NewEmbedder(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	creds, err := readCredentials(ctx, c, secrets)
	if err != nil {
		return nil, err
	}
	baseModelID, err := p.resolve(ctx, creds, profile.Model)
	if err != nil {
		return nil, err
	}
	f := familyOf(baseModelID)
	if !f.embeds() {
		return nil, fmt.Errorf("%s is not an embedding model", profile.Model)
	}
	if err := validateEmbeddingProfile(profile, f); err != nil {
		return nil, err
	}
	return &bedrockEmbedder{client: p.runtimeClient(creds), profile: profile, family: f}, nil
}
