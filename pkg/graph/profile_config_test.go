package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
)

// responseContext is what gqlgen gives a resolver: a place for field errors.
func responseContext() context.Context {
	return graphql.WithResponseContext(context.Background(), graphql.DefaultErrorPresenter, graphql.DefaultRecover)
}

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
	ctx := responseContext()
	out := profileConfigToGraphQL(ctx, conf)
	if *out.ReasoningEffort != model.ReasoningEffort("XHIGH") || *out.ThinkingBudgetTokens != 2048 || out.Model != "m" {
		t.Fatalf("got %+v", out)
	}
	if errs := graphql.GetErrors(ctx); len(errs) != 0 {
		t.Fatalf("got errors %v", errs)
	}
}

func TestAnAbsentInputFieldStaysAbsent(t *testing.T) {
	conf := profileConfigFromInput(&model.ModelProfileConfigInput{Model: "m"})
	if len(conf.SetParameters()) != 0 {
		t.Fatalf("got %v", conf.SetParameters())
	}
	out := profileConfigToGraphQL(responseContext(), conf)
	if out.MaxTokens != nil || out.ReasoningEffort != nil {
		t.Fatalf("got %+v", out)
	}
}

// A stored value outside the enum can only come from a rollback after a
// release that added a value, or from a hand edit. It reads back as null
// with a field error, so the rest of the profile still reads and the client
// sees why the field is empty (spec decision 9).
func TestAStoredReasoningEffortOutsideTheEnumIsNullWithAFieldError(t *testing.T) {
	ctx := responseContext()
	out := profileConfigToGraphQL(ctx, &rtmodel.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(rtmodel.ReasoningEffort("weird"))})
	if out.ReasoningEffort != nil || out.Model != "m" {
		t.Fatalf("got %+v", out)
	}
	errs := graphql.GetErrors(ctx)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "weird") {
		t.Fatalf("got errors %v", errs)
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
