package anthropic

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

const (
	thinkingTypeAdaptive     model.ThinkingType = "adaptive"
	thinkingTypeEnabled      model.ThinkingType = "enabled"
	thinkingTypeDisabled     model.ThinkingType = "disabled"
	thinkingTypeBetweenTools model.ThinkingType = "between_tools"

	thinkingDisplaySummarized model.ThinkingDisplay = "summarized"
	thinkingDisplayUpdates    model.ThinkingDisplay = "updates"
	thinkingDisplayOmitted    model.ThinkingDisplay = "omitted"
)

var acceptedThinkingTypes = []model.ThinkingType{thinkingTypeAdaptive, thinkingTypeEnabled, thinkingTypeDisabled, thinkingTypeBetweenTools}

var acceptedThinkingDisplays = []model.ThinkingDisplay{thinkingDisplaySummarized, thinkingDisplayUpdates, thinkingDisplayOmitted}

// thinkingDisplayUpdatesBeta lets a request ask for display "updates".
const thinkingDisplayUpdatesBeta = "thinking-display-updates-2026-08-18"

// The Models API reports adaptive and enabled thinking and the effort levels,
// but not the rules below, so they go by model ID. Models released later are
// assumed to behave like the newest ones, so the rules name the older models.

// olderGenerations are the model generations before Claude Sonnet 5 and
// Claude Opus 5, by the start of their IDs.
var olderGenerations = []string{"claude-3", "claude-haiku-4", "claude-sonnet-4", "claude-opus-4"}

// inGeneration reports whether modelID starts with one of the prefixes.
func inGeneration(modelID string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if modelID == prefix || strings.HasPrefix(modelID, prefix+"-") {
			return true
		}
	}
	return false
}

// isModel reports whether modelID is one of the models or a dated ID of one,
// so claude-opus-5 matches claude-opus-5-20260101 but not claude-opus-5-5.
func isModel(modelID string, models ...string) bool {
	for _, m := range models {
		if modelID == m || strings.HasPrefix(modelID, m+"-20") {
			return true
		}
	}
	return false
}

// takesThinkingOff reports whether a model accepts thinking type "disabled".
// Later models always think. Claude Opus 5 and Claude Haiku 5.5 accept it
// only at effort high or below.
func takesThinkingOff(modelID string) bool {
	return inGeneration(modelID, olderGenerations) || isModel(modelID, "claude-sonnet-5", "claude-opus-5", "claude-haiku-5-5")
}

// takesThinkingOffOnlyAtHighOrBelow reports whether a model rejects thinking
// type "disabled" at effort xhigh or max.
func takesThinkingOffOnlyAtHighOrBelow(modelID string) bool {
	return isModel(modelID, "claude-opus-5", "claude-haiku-5-5")
}

// writesProgressUpdates reports whether a model writes progress updates
// between tool calls, which display "updates" shows.
func writesProgressUpdates(modelID string) bool {
	return !inGeneration(modelID, olderGenerations) &&
		!isModel(modelID, "claude-sonnet-5", "claude-opus-5", "claude-mythos-5", "claude-mythos-preview", "claude-haiku-5-5")
}

// takesBetweenTools reports whether a model accepts thinking type
// "between_tools".
func takesBetweenTools(modelID string) bool {
	return isModel(modelID, "claude-sonnet-5-5")
}

// thinkingTypesFor is the thinking types a model accepts at some effort, by
// model ID. The Models API reports adaptive and enabled per model, so this
// list keeps both and the listing narrows it.
func thinkingTypesFor(modelID string) []model.ThinkingType {
	out := []model.ThinkingType{thinkingTypeAdaptive, thinkingTypeEnabled}
	if takesThinkingOff(modelID) {
		out = append(out, thinkingTypeDisabled)
	}
	if takesBetweenTools(modelID) {
		out = append(out, thinkingTypeBetweenTools)
	}
	return out
}

// thinkingDisplaysFor is the thinking displays a model accepts, by model ID.
func thinkingDisplaysFor(modelID string) []model.ThinkingDisplay {
	out := []model.ThinkingDisplay{thinkingDisplaySummarized}
	if writesProgressUpdates(modelID) {
		out = append(out, thinkingDisplayUpdates)
	}
	return append(out, thinkingDisplayOmitted)
}

// resolvedThinkingType is the thinking type a profile asks for. A profile
// that names none but sets a budget asks for enabled, and one that sets only
// a display asks for adaptive. Otherwise the request sends no thinking and
// the model runs its default.
func resolvedThinkingType(profile *model.ProfileConfig) (model.ThinkingType, bool) {
	switch {
	case profile.ThinkingType.HasValue():
		return profile.ThinkingType.Value(), true
	case profile.ThinkingBudgetTokens.HasValue():
		return thinkingTypeEnabled, true
	case profile.ThinkingDisplay.HasValue():
		return thinkingTypeAdaptive, true
	}
	return "", false
}

// validateThinking holds the thinking settings of a profile to what the model
// accepts.
func validateThinking(profile *model.ProfileConfig) error {
	if profile.ThinkingType.HasValue() && !slices.Contains(acceptedThinkingTypes, profile.ThinkingType.Value()) {
		return fmt.Errorf("Anthropic does not accept thinkingType %q; accepted: %v", profile.ThinkingType.Value(), acceptedThinkingTypes)
	}
	if profile.ThinkingDisplay.HasValue() && !slices.Contains(acceptedThinkingDisplays, profile.ThinkingDisplay.Value()) {
		return fmt.Errorf("Anthropic does not accept thinkingDisplay %q; accepted: %v", profile.ThinkingDisplay.Value(), acceptedThinkingDisplays)
	}
	thinkingType, ok := resolvedThinkingType(profile)
	if !ok {
		return nil
	}
	// An unset effort runs the API default, which is high or below on every
	// model these rules name.
	effort := profile.ReasoningEffort.Value()
	highestEffort := effort == "xhigh" || effort == "max"

	if thinkingType == thinkingTypeEnabled && !profile.ThinkingBudgetTokens.HasValue() {
		return errors.New("thinkingType enabled needs thinkingBudgetTokens")
	}
	if thinkingType != thinkingTypeEnabled && profile.ThinkingBudgetTokens.HasValue() {
		return fmt.Errorf("thinkingBudgetTokens needs thinkingType enabled, not %s", thinkingType)
	}
	if !slices.Contains(thinkingTypesFor(profile.Model), thinkingType) {
		if thinkingType == thinkingTypeDisabled {
			return fmt.Errorf("%s always thinks and does not accept thinkingType disabled; lower reasoningEffort instead", profile.Model)
		}
		return fmt.Errorf("%s does not accept thinkingType %s", profile.Model, thinkingType)
	}
	if highestEffort {
		if thinkingType == thinkingTypeDisabled && takesThinkingOffOnlyAtHighOrBelow(profile.Model) {
			return fmt.Errorf("%s accepts thinkingType disabled only at reasoningEffort high or below", profile.Model)
		}
		if thinkingType == thinkingTypeBetweenTools {
			return errors.New("thinkingType between_tools needs reasoningEffort high or below")
		}
	}
	if profile.ThinkingDisplay.HasValue() {
		if thinkingType == thinkingTypeDisabled || thinkingType == thinkingTypeBetweenTools {
			return fmt.Errorf("thinkingDisplay does not apply to thinkingType %s", thinkingType)
		}
		if !slices.Contains(thinkingDisplaysFor(profile.Model), profile.ThinkingDisplay.Value()) {
			return fmt.Errorf("%s writes no progress updates, so it does not accept thinkingDisplay updates", profile.Model)
		}
	}
	return nil
}

// returnsOnlyProgressUpdates reports whether the only thinking blocks that
// come back with text are progress updates: display "updates" hides the
// reasoning, and thinking type "between_tools" does no reasoning.
func returnsOnlyProgressUpdates(profile *model.ProfileConfig) bool {
	thinkingType, ok := resolvedThinkingType(profile)
	if !ok {
		return false
	}
	return thinkingType == thinkingTypeBetweenTools || profile.ThinkingDisplay.Value() == thinkingDisplayUpdates
}

// thinkingParam is the thinking object of a request, and whether the request
// needs the beta for display "updates".
func thinkingParam(profile *model.ProfileConfig) (anthropic.ThinkingConfigParamUnion, bool) {
	thinkingType, ok := resolvedThinkingType(profile)
	if !ok {
		return anthropic.ThinkingConfigParamUnion{}, false
	}
	display := profile.ThinkingDisplay.Value()
	switch thinkingType {
	case thinkingTypeEnabled:
		return anthropic.ThinkingConfigParamUnion{OfEnabled: &anthropic.ThinkingConfigEnabledParam{
			BudgetTokens: int64(profile.ThinkingBudgetTokens.Value()),
			Display:      anthropic.ThinkingConfigEnabledDisplay(display),
		}}, display == thinkingDisplayUpdates
	case thinkingTypeDisabled:
		return anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}, false
	case thinkingTypeBetweenTools:
		// The SDK has no type for between_tools yet.
		raw, _ := json.Marshal(map[string]string{"type": string(thinkingTypeBetweenTools)})
		return param.Override[anthropic.ThinkingConfigParamUnion](json.RawMessage(raw)), false
	default:
		return anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{
			Display: anthropic.ThinkingConfigAdaptiveDisplay(display),
		}}, display == thinkingDisplayUpdates
	}
}
