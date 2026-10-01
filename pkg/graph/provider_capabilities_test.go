package graph

import (
	"context"
	"slices"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestCapabilitiesMatchASavedProviderOfTheType(t *testing.T) {
	r := &Resolver{providers: provider.Default}
	ctx := context.Background()
	for _, a := range providerAdapters {
		t.Run(string(a.graphQLType()), func(t *testing.T) {
			got, err := r.Query().ModelProviderCapabilities(ctx, a.graphQLType())
			if err != nil {
				t.Fatalf("capabilities: %v", err)
			}
			saved := &configuration.ModelProvider{ProviderType: a.providerType()}
			models, err := r.ModelProvider().SupportsModelProfiles(ctx, saved)
			if err != nil {
				t.Fatalf("supportsModelProfiles: %v", err)
			}
			embeddings, err := r.ModelProvider().SupportsEmbeddingProfiles(ctx, saved)
			if err != nil {
				t.Fatalf("supportsEmbeddingProfiles: %v", err)
			}
			params, err := r.ModelProvider().SupportedParameters(ctx, saved)
			if err != nil {
				t.Fatalf("supportedParameters: %v", err)
			}
			if got.SupportsModelProfiles != models {
				t.Errorf("supportsModelProfiles = %v, a saved provider says %v", got.SupportsModelProfiles, models)
			}
			if got.SupportsEmbeddingProfiles != embeddings {
				t.Errorf("supportsEmbeddingProfiles = %v, a saved provider says %v", got.SupportsEmbeddingProfiles, embeddings)
			}
			if !slices.Equal(got.SupportedParameters, params) {
				t.Errorf("supportedParameters = %v, a saved provider says %v", got.SupportedParameters, params)
			}
		})
	}
}

// TestCapabilitiesMatchASavedProviderOfTheType passes even if every type
// reports the same value. This test pins one type that embeds and one type
// that does not.
func TestCapabilitiesSayWhichTypesEmbed(t *testing.T) {
	r := &Resolver{providers: provider.Default}
	ctx := context.Background()
	for typ, want := range map[model.ModelProviderType]bool{
		model.ModelProviderTypeOpenAi:    true,
		model.ModelProviderTypeAnthropic: false,
	} {
		got, err := r.Query().ModelProviderCapabilities(ctx, typ)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if got.SupportsEmbeddingProfiles != want {
			t.Errorf("%s: supportsEmbeddingProfiles = %v, want %v", typ, got.SupportsEmbeddingProfiles, want)
		}
	}
}

func TestCapabilitiesOfAnUnknownTypeIsAnError(t *testing.T) {
	r := &Resolver{providers: provider.Default}
	if _, err := r.Query().ModelProviderCapabilities(context.Background(), model.ModelProviderType("NOPE")); err == nil {
		t.Fatal("got no error for an unknown provider type")
	}
}
