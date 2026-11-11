package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// An empty registry knows no provider type, so each call below fails only
// if it reads the registry it is given and not provider.Default.
func TestValidationUsesTheRegistryItIsGiven(t *testing.T) {
	empty := provider.NewRegistry()
	_, err := validatedProfileConfig(empty, configuration.ModelProviderTypeAnthropic,
		&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(16))})
	if !errors.Is(err, provider.ErrUnknownProviderType) {
		t.Errorf("model profile: got %v, want ErrUnknownProviderType", err)
	}
	_, _, err = validatedEmbeddingConfig(context.Background(), empty, openAIProvider(), fakeKey,
		&model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536})
	if err == nil {
		t.Error("embedding profile: got no error from an empty registry")
	}
}

func TestTheProviderFieldsUseTheResolversRegistry(t *testing.T) {
	r := &Resolver{providers: provider.NewRegistry()}
	ctx := context.Background()
	saved := &configuration.ModelProvider{ProviderType: configuration.ModelProviderTypeOpenAI}
	if _, err := r.ModelProvider().SupportedParameters(ctx, saved); !errors.Is(err, provider.ErrUnknownProviderType) {
		t.Errorf("supportedParameters: got %v, want ErrUnknownProviderType", err)
	}
	if embeds, _ := r.ModelProvider().SupportsEmbeddingProfiles(ctx, saved); embeds {
		t.Error("supportsEmbeddingProfiles is true for a type the registry does not hold")
	}
}

// The fake lists one model, "m". The real Anthropic provider would call the
// service with the key "k" and fail.
func TestTheModelListingUsesTheResolversRegistry(t *testing.T) {
	r, _, _ := providerResolver(t)
	got, err := r.Query().ModelProviderModels(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "m" {
		t.Fatalf("got %+v, want the fake's one model", got)
	}
}
