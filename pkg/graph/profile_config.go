package graph

import (
	"context"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// The profile config has one shape for every provider, so this mapping is
// shared and no adapter takes part.

// profileConfigFromInput changes case only. gqlgen has already checked the
// enum value against the schema; the vendor's ValidateProfile runs in the
// registry after this mapping.
func profileConfigFromInput(in *model.ModelProfileConfigInput) *rtmodel.ProfileConfig {
	out := &rtmodel.ProfileConfig{
		Model:                in.Model,
		MaxTokens:            OptOfOmittable(in.MaxTokens),
		Temperature:          OptOfOmittable(in.Temperature),
		TopP:                 OptOfOmittable(in.TopP),
		TopK:                 OptOfOmittable(in.TopK),
		ThinkingBudgetTokens: OptOfOmittable(in.ThinkingBudgetTokens),
	}
	if in.ReasoningEffort.IsSet() && in.ReasoningEffort.Value() != nil {
		out.ReasoningEffort = optional.Of(rtmodel.ReasoningEffort(strings.ToLower(string(*in.ReasoningEffort.Value()))))
	}
	if in.ThinkingType.IsSet() && in.ThinkingType.Value() != nil {
		out.ThinkingType = optional.Of(rtmodel.ThinkingType(strings.ToLower(string(*in.ThinkingType.Value()))))
	}
	if in.ThinkingDisplay.IsSet() && in.ThinkingDisplay.Value() != nil {
		out.ThinkingDisplay = optional.Of(rtmodel.ThinkingDisplay(strings.ToLower(string(*in.ThinkingDisplay.Value()))))
	}
	return out
}

// enumToGraphQL upper-cases a stored value. The runtime set is open and the
// enum is not, so a stored value outside the enum becomes nil with a field
// error on the response (spec decision 9). It is never dropped silently.
func enumToGraphQL[R ~string, G interface {
	~string
	IsValid() bool
}](ctx context.Context, field string, v optional.Optional[R]) *G {
	if !v.HasValue() {
		return nil
	}
	out := G(strings.ToUpper(string(v.Value())))
	if !out.IsValid() {
		graphql.AddErrorf(ctx, "stored %s %q is not a value of the enum", field, v.Value())
		return nil
	}
	return &out
}

func reasoningEffortToGraphQL(ctx context.Context, v optional.Optional[rtmodel.ReasoningEffort]) *model.ReasoningEffort {
	return enumToGraphQL[rtmodel.ReasoningEffort, model.ReasoningEffort](ctx, "reasoningEffort", v)
}

func thinkingTypeToGraphQL(ctx context.Context, v optional.Optional[rtmodel.ThinkingType]) *model.ThinkingType {
	return enumToGraphQL[rtmodel.ThinkingType, model.ThinkingType](ctx, "thinkingType", v)
}

func thinkingDisplayToGraphQL(ctx context.Context, v optional.Optional[rtmodel.ThinkingDisplay]) *model.ThinkingDisplay {
	return enumToGraphQL[rtmodel.ThinkingDisplay, model.ThinkingDisplay](ctx, "thinkingDisplay", v)
}

func profileConfigToGraphQL(ctx context.Context, c *rtmodel.ProfileConfig) *model.ModelProfileConfig {
	return &model.ModelProfileConfig{
		Model:                c.Model,
		MaxTokens:            OptionalToPointer(c.MaxTokens),
		Temperature:          OptionalToPointer(c.Temperature),
		TopP:                 OptionalToPointer(c.TopP),
		TopK:                 OptionalToPointer(c.TopK),
		ThinkingBudgetTokens: OptionalToPointer(c.ThinkingBudgetTokens),
		ReasoningEffort:      reasoningEffortToGraphQL(ctx, c.ReasoningEffort),
		ThinkingType:         thinkingTypeToGraphQL(ctx, c.ThinkingType),
		ThinkingDisplay:      thinkingDisplayToGraphQL(ctx, c.ThinkingDisplay),
	}
}

func profileDefaultsToGraphQL(ctx context.Context, c *rtmodel.ProfileConfig) *model.ModelProfileConfigDefaults {
	return &model.ModelProfileConfigDefaults{
		MaxTokens:            OptionalToPointer(c.MaxTokens),
		Temperature:          OptionalToPointer(c.Temperature),
		TopP:                 OptionalToPointer(c.TopP),
		TopK:                 OptionalToPointer(c.TopK),
		ThinkingBudgetTokens: OptionalToPointer(c.ThinkingBudgetTokens),
		ReasoningEffort:      reasoningEffortToGraphQL(ctx, c.ReasoningEffort),
		ThinkingType:         thinkingTypeToGraphQL(ctx, c.ThinkingType),
		ThinkingDisplay:      thinkingDisplayToGraphQL(ctx, c.ThinkingDisplay),
	}
}

var parameterNames = map[rtmodel.Parameter]model.ProfileParameter{
	rtmodel.ParameterMaxTokens:            model.ProfileParameter("MAX_TOKENS"),
	rtmodel.ParameterTemperature:          model.ProfileParameter("TEMPERATURE"),
	rtmodel.ParameterTopP:                 model.ProfileParameter("TOP_P"),
	rtmodel.ParameterTopK:                 model.ProfileParameter("TOP_K"),
	rtmodel.ParameterThinkingBudgetTokens: model.ProfileParameter("THINKING_BUDGET_TOKENS"),
	rtmodel.ParameterReasoningEffort:      model.ProfileParameter("REASONING_EFFORT"),
	rtmodel.ParameterThinkingType:         model.ProfileParameter("THINKING_TYPE"),
	rtmodel.ParameterThinkingDisplay:      model.ProfileParameter("THINKING_DISPLAY"),
}

func parametersToGraphQL(ps []rtmodel.Parameter) []model.ProfileParameter {
	if ps == nil {
		return nil
	}
	out := make([]model.ProfileParameter, 0, len(ps))
	for _, p := range ps {
		out = append(out, parameterNames[p])
	}
	return out
}

func modelInfoToGraphQL(ctx context.Context, info provider.ModelInfo) *model.ModelInfo {
	return &model.ModelInfo{
		ID:                  info.ID,
		DisplayName:         info.DisplayName,
		SupportedParameters: parametersToGraphQL(info.SupportedParameters),
		Defaults:            profileDefaultsToGraphQL(ctx, &info.Defaults),
	}
}
