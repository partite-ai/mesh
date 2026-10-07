package graph

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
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
			assertCapabilitiesMatch(t, r, saved, got)
		})
	}
}

// assertCapabilitiesMatch compares each capability field with the field of
// the same name on a saved provider.
func assertCapabilitiesMatch(t *testing.T, r *Resolver, saved *configuration.ModelProvider, got *model.ModelProviderCapabilities) {
	t.Helper()
	ctx := context.Background()
	field := r.ModelProvider()
	models, err := field.SupportsModelProfiles(ctx, saved)
	if err != nil {
		t.Fatalf("supportsModelProfiles: %v", err)
	}
	embeddings, err := field.SupportsEmbeddingProfiles(ctx, saved)
	if err != nil {
		t.Fatalf("supportsEmbeddingProfiles: %v", err)
	}
	params, err := field.SupportedParameters(ctx, saved)
	if err != nil {
		t.Fatalf("supportedParameters: %v", err)
	}
	required, err := field.RequiredParameters(ctx, saved)
	if err != nil {
		t.Fatalf("requiredParameters: %v", err)
	}
	bounds, err := field.Bounds(ctx, saved)
	if err != nil {
		t.Fatalf("bounds: %v", err)
	}
	efforts, err := field.ReasoningEfforts(ctx, saved)
	if err != nil {
		t.Fatalf("reasoningEfforts: %v", err)
	}
	embeddingParams, err := field.SupportedEmbeddingParameters(ctx, saved)
	if err != nil {
		t.Fatalf("supportedEmbeddingParameters: %v", err)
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
	if !reflect.DeepEqual(got.RequiredParameters, required) {
		t.Errorf("requiredParameters = %v, a saved provider says %v", got.RequiredParameters, required)
	}
	if !reflect.DeepEqual(got.Bounds, bounds) {
		t.Errorf("bounds = %v, a saved provider says %v", got.Bounds, bounds)
	}
	if !reflect.DeepEqual(got.ReasoningEfforts, efforts) {
		t.Errorf("reasoningEfforts = %#v, a saved provider says %#v", got.ReasoningEfforts, efforts)
	}
	if !reflect.DeepEqual(got.SupportedEmbeddingParameters, embeddingParams) {
		t.Errorf("supportedEmbeddingParameters = %v, a saved provider says %v", got.SupportedEmbeddingParameters, embeddingParams)
	}
}

// With no catalog, as in self-hosted mesh, the server knows no provider
// default: no required parameter, no bound, and efforts unknown (null).
func TestWithNoCatalogTheProviderFieldsAreEmptyAndEffortsAreUnknown(t *testing.T) {
	r := &Resolver{providers: provider.Default}
	got, err := r.Query().ModelProviderCapabilities(context.Background(), model.ModelProviderTypeOpenAi)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.RequiredParameters) != 0 || got.Bounds == nil || len(got.Bounds) != 0 {
		t.Errorf("required %#v, bounds %#v; want no required parameter and an empty non-nil bounds list", got.RequiredParameters, got.Bounds)
	}
	if got.ReasoningEfforts != nil {
		t.Errorf("reasoningEfforts %#v, want nil", got.ReasoningEfforts)
	}
}

// The provider fields read the catalog's provider default row, and no
// prefix or exact row. supportedEmbeddingParameters comes from the
// embedding provider and is empty for a type that does not embed.
func TestTheProviderFieldsComeFromTheCatalogDefaultRow(t *testing.T) {
	f := newFakeProbes()
	f.registry.UseCatalog(catalog.Table{Overrides: []catalog.Entry{
		{Provider: rtmodel.ProviderTypeAnthropic, Prefix: true, ID: "",
			RequiredParameters: []rtmodel.Parameter{rtmodel.ParameterMaxTokens},
			Bounds: map[rtmodel.Parameter]catalog.Bounds{
				rtmodel.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
				rtmodel.ParameterTemperature: {Min: 0, Max: 1, Step: 0.01},
			},
			ReasoningEfforts: []rtmodel.ReasoningEffort{"low", "high"}},
		{Provider: rtmodel.ProviderTypeAnthropic, Prefix: true, ID: "claude", Flagship: true,
			ReasoningEfforts: []rtmodel.ReasoningEffort{"max"}},
	}})
	r := &Resolver{providers: f.registry}
	ctx := context.Background()

	got, err := r.Query().ModelProviderCapabilities(ctx, model.ModelProviderTypeAnthropic)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.RequiredParameters, []model.ProfileParameter{"MAX_TOKENS"}) {
		t.Errorf("requiredParameters %v", got.RequiredParameters)
	}
	wantBounds := []*model.ParameterBounds{
		{Parameter: "TEMPERATURE", Min: 0, Max: 1, Step: 0.01},
		{Parameter: "TOP_P", Min: 0, Max: 1, Step: 0.01},
	}
	if !reflect.DeepEqual(got.Bounds, wantBounds) {
		t.Errorf("bounds %v, want temperature then topP", got.Bounds)
	}
	if !slices.Equal(got.ReasoningEfforts, []model.ReasoningEffort{model.ReasoningEffortLow, model.ReasoningEffortHigh}) {
		t.Errorf("reasoningEfforts %v, want the default row's [LOW HIGH]", got.ReasoningEfforts)
	}
	if got.SupportedEmbeddingParameters == nil || len(got.SupportedEmbeddingParameters) != 0 {
		t.Errorf("supportedEmbeddingParameters %#v, want empty for a type that does not embed", got.SupportedEmbeddingParameters)
	}
	assertCapabilitiesMatch(t, r, &configuration.ModelProvider{ProviderType: rtmodel.ProviderTypeAnthropic}, got)
}

func TestAGoogleProviderTakesATaskType(t *testing.T) {
	r := &Resolver{providers: provider.Default}
	got, err := r.Query().ModelProviderCapabilities(context.Background(), model.ModelProviderTypeGoogleGenAi)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.SupportedEmbeddingParameters, []model.EmbeddingParameter{model.EmbeddingParameterTaskType}) {
		t.Fatalf("supportedEmbeddingParameters %v, want [TASK_TYPE]", got.SupportedEmbeddingParameters)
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
