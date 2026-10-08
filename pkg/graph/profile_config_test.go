package graph

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestAProfileInputRoundTripsEveryField(t *testing.T) {
	in := &model.ModelProfileConfigInput{
		Model:                "m",
		MaxTokens:            graphql.OmittableOf(ptr(10)),
		Temperature:          graphql.OmittableOf(ptr(0.5)),
		TopP:                 graphql.OmittableOf(ptr(0.9)),
		TopK:                 graphql.OmittableOf(ptr(4)),
		ThinkingBudgetTokens: graphql.OmittableOf(ptr(2048)),
		ReasoningEffort:      graphql.OmittableOf(ptr(model.ReasoningEffort("XHIGH"))),
	}
	conf := profileConfigFromInput(in)
	if conf.ReasoningEffort.Value() != rtmodel.ReasoningEffort("xhigh") || conf.TopK.Value() != 4 {
		t.Fatalf("got %+v", conf)
	}
	out := profileConfigToGraphQL(context.Background(), conf)
	if *out.ReasoningEffort != model.ReasoningEffort("XHIGH") || *out.ThinkingBudgetTokens != 2048 || out.Model != "m" {
		t.Fatalf("got %+v", out)
	}
}

func TestAnAbsentInputFieldStaysAbsent(t *testing.T) {
	conf := profileConfigFromInput(&model.ModelProfileConfigInput{Model: "m"})
	if len(conf.SetParameters()) != 0 {
		t.Fatalf("got %v", conf.SetParameters())
	}
	out := profileConfigToGraphQL(context.Background(), conf)
	if out.MaxTokens != nil || out.ReasoningEffort != nil {
		t.Fatalf("got %+v", out)
	}
}

func TestParametersMapToTheEnum(t *testing.T) {
	got := parametersToGraphQL(rtmodel.AllParameters)
	if len(got) != 8 || got[0] != model.ProfileParameter("MAX_TOKENS") || got[7] != model.ProfileParameter("THINKING_DISPLAY") {
		t.Fatalf("got %v", got)
	}
	if parametersToGraphQL(nil) != nil {
		t.Fatal("nil should stay nil")
	}
}

func TestAnEmbeddingInputRoundTrips(t *testing.T) {
	in := &model.EmbeddingProfileConfigInput{
		Model:          "e",
		Dimensions:     768,
		SendDimensions: graphql.OmittableOf(ptr(true)),
		TaskType:       graphql.OmittableOf(ptr("RETRIEVAL_DOCUMENT")),
	}
	conf := embeddingConfigFromInput(in)
	if !conf.SendDimensions || conf.TaskType != "RETRIEVAL_DOCUMENT" || conf.Dimensions != 768 {
		t.Fatalf("got %+v", conf)
	}
	out := embeddingConfigToGraphQL(conf)
	if *out.TaskType != "RETRIEVAL_DOCUMENT" || !out.SendDimensions {
		t.Fatalf("got %+v", out)
	}
	if embeddingConfigToGraphQL(&rtmodel.EmbeddingProfileConfig{Model: "e", Dimensions: 3}).TaskType != nil {
		t.Fatal("empty taskType should be null")
	}
}

func TestAListedModelCarriesEveryField(t *testing.T) {
	got := listedModelToGraphQL(provider.ListedModel{
		ID:                  "gpt-5",
		DisplayName:         "GPT-5",
		Role:                catalog.RoleChat,
		SupportedParameters: []rtmodel.Parameter{rtmodel.ParameterMaxTokens},
		Defaults:            rtmodel.ProfileConfig{Temperature: optional.Of(1.0), MaxTokens: optional.Of(10)},
		RequiredParameters:  []rtmodel.Parameter{rtmodel.ParameterMaxTokens},
		Bounds: map[rtmodel.Parameter]catalog.Bounds{
			rtmodel.ParameterTopP:      {Min: 0, Max: 1, Step: 0.01},
			rtmodel.ParameterMaxTokens: {Min: 1, Max: 128000, Step: 1},
		},
		ReasoningEfforts: []rtmodel.ReasoningEffort{"low", "high"},
		Flagship:         true,
	})
	if got.ID != "gpt-5" || got.DisplayName != "GPT-5" || !got.Flagship {
		t.Errorf("got %+v", got)
	}
	if !slices.Equal(got.SupportedParameters, []model.ProfileParameter{"MAX_TOKENS"}) ||
		!slices.Equal(got.RequiredParameters, []model.ProfileParameter{"MAX_TOKENS"}) {
		t.Errorf("supported %v, required %v", got.SupportedParameters, got.RequiredParameters)
	}
	wantBounds := []*model.ParameterBounds{
		{Parameter: "MAX_TOKENS", Min: 1, Max: 128000, Step: 1},
		{Parameter: "TOP_P", Min: 0, Max: 1, Step: 0.01},
	}
	if !reflect.DeepEqual(got.Bounds, wantBounds) {
		t.Errorf("bounds %v, want enum order", got.Bounds)
	}
	if !slices.Equal(got.ReasoningEfforts, []model.ReasoningEffort{model.ReasoningEffortLow, model.ReasoningEffortHigh}) {
		t.Errorf("efforts %v", got.ReasoningEfforts)
	}
	if got.Defaults.Temperature == nil || *got.Defaults.Temperature != 1.0 {
		t.Errorf("defaults %+v, want temperature 1", got.Defaults)
	}
	if got.Embedding != nil {
		t.Errorf("a chat model has embedding %+v", got.Embedding)
	}
}

func TestNilEffortsMapToNullAndEmptyEffortsToAnEmptyList(t *testing.T) {
	unknown := listedModelToGraphQL(provider.ListedModel{Role: catalog.RoleChat})
	if unknown.ReasoningEfforts != nil {
		t.Errorf("nil efforts map to %#v, want nil", unknown.ReasoningEfforts)
	}
	if len(unknown.RequiredParameters) != 0 || unknown.Bounds == nil {
		t.Errorf("required %#v, bounds %#v; want no required parameter and an empty non-nil bounds list", unknown.RequiredParameters, unknown.Bounds)
	}
	none := listedModelToGraphQL(provider.ListedModel{Role: catalog.RoleChat, ReasoningEfforts: []rtmodel.ReasoningEffort{}})
	if none.ReasoningEfforts == nil || len(none.ReasoningEfforts) != 0 {
		t.Errorf("empty efforts map to %#v, want an empty non-nil list", none.ReasoningEfforts)
	}
}

func TestThinkingValuesMapToTheEnumsAndUnknownValuesAreLeftOut(t *testing.T) {
	got := listedModelToGraphQL(provider.ListedModel{
		Role:             catalog.RoleChat,
		ThinkingTypes:    []rtmodel.ThinkingType{"adaptive", "deep", "between_tools"},
		ThinkingDisplays: []rtmodel.ThinkingDisplay{},
	})
	if !slices.Equal(got.ThinkingTypes, []model.ThinkingType{model.ThinkingTypeAdaptive, model.ThinkingTypeBetweenTools}) {
		t.Errorf("types %v, want [ADAPTIVE BETWEEN_TOOLS]", got.ThinkingTypes)
	}
	if got.ThinkingDisplays == nil || len(got.ThinkingDisplays) != 0 {
		t.Errorf("displays %#v, want an empty non-nil list", got.ThinkingDisplays)
	}
	unknown := listedModelToGraphQL(provider.ListedModel{Role: catalog.RoleChat})
	if unknown.ThinkingTypes != nil || unknown.ThinkingDisplays != nil {
		t.Errorf("types %#v, displays %#v; want nil for both", unknown.ThinkingTypes, unknown.ThinkingDisplays)
	}
}

func TestAnEmbeddingModelCarriesItsDefaultDimensions(t *testing.T) {
	sized := listedModelToGraphQL(provider.ListedModel{Role: catalog.RoleEmbedding, Dimensions: 1536})
	if sized.Embedding == nil || sized.Embedding.DefaultDimensions == nil || *sized.Embedding.DefaultDimensions != 1536 {
		t.Errorf("embedding %+v, want defaultDimensions 1536", sized.Embedding)
	}
	unsized := listedModelToGraphQL(provider.ListedModel{Role: catalog.RoleEmbedding})
	if unsized.Embedding == nil || unsized.Embedding.DefaultDimensions != nil {
		t.Errorf("embedding %+v, want an object with null defaultDimensions", unsized.Embedding)
	}
}
