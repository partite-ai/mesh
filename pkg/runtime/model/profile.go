package model

import "github.com/partite-ai/optional"

// Parameter names one inference setting of a profile. A provider declares
// which parameters it accepts.
type Parameter string

const (
	ParameterMaxTokens            Parameter = "maxTokens"
	ParameterTemperature          Parameter = "temperature"
	ParameterTopP                 Parameter = "topP"
	ParameterTopK                 Parameter = "topK"
	ParameterThinkingBudgetTokens Parameter = "thinkingBudgetTokens"
	ParameterReasoningEffort      Parameter = "reasoningEffort"
	ParameterThinkingType         Parameter = "thinkingType"
	ParameterThinkingDisplay      Parameter = "thinkingDisplay"
)

// AllParameters lists every parameter, in the order the API shows them.
var AllParameters = []Parameter{
	ParameterMaxTokens,
	ParameterTemperature,
	ParameterTopP,
	ParameterTopK,
	ParameterThinkingBudgetTokens,
	ParameterReasoningEffort,
	ParameterThinkingType,
	ParameterThinkingDisplay,
}

// ReasoningEffort is the effort a reasoning model spends. The set is
// closed: a profile holds one of the values below, and a catalog row lists
// the values its model accepts. The GraphQL ReasoningEffort enum has the
// same values, upper-cased.
type ReasoningEffort string

// ThinkingType is how a model thinks. The set is open; each provider accepts
// its own values. Known values: adaptive, enabled, disabled, between_tools.
type ThinkingType string

// ThinkingDisplay is what a model returns of its thinking. The set is open;
// each provider accepts its own values. Known values: summarized, updates,
// omitted.
type ThinkingDisplay string

const (
	ReasoningEffortNone    ReasoningEffort = "none"
	ReasoningEffortMinimal ReasoningEffort = "minimal"
	ReasoningEffortLow     ReasoningEffort = "low"
	ReasoningEffortMedium  ReasoningEffort = "medium"
	ReasoningEffortHigh    ReasoningEffort = "high"
	ReasoningEffortXHigh   ReasoningEffort = "xhigh"
	ReasoningEffortMax     ReasoningEffort = "max"
)

// Valid says whether e is one of the values above.
func (e ReasoningEffort) Valid() bool {
	switch e {
	case ReasoningEffortNone, ReasoningEffortMinimal, ReasoningEffortLow, ReasoningEffortMedium,
		ReasoningEffortHigh, ReasoningEffortXHigh, ReasoningEffortMax:
		return true
	}
	return false
}

// ProfileConfig is what a model profile holds, for every provider type. The
// JSON names are the ones the rows already hold.
type ProfileConfig struct {
	Model                string                             `json:"model"`
	MaxTokens            optional.Optional[int]             `json:"maxTokens,omitzero"`
	Temperature          optional.Optional[float64]         `json:"temperature,omitzero"`
	TopP                 optional.Optional[float64]         `json:"topP,omitzero"`
	TopK                 optional.Optional[int]             `json:"topK,omitzero"`
	ThinkingBudgetTokens optional.Optional[int]             `json:"thinkingBudgetTokens,omitzero"`
	ReasoningEffort      optional.Optional[ReasoningEffort] `json:"reasoningEffort,omitzero"`
	ThinkingType         optional.Optional[ThinkingType]    `json:"thinkingType,omitzero"`
	ThinkingDisplay      optional.Optional[ThinkingDisplay] `json:"thinkingDisplay,omitzero"`
}

// SetParameters returns the parameters that hold a value, in AllParameters
// order. A parameter set to null counts as absent.
func (c *ProfileConfig) SetParameters() []Parameter {
	var out []Parameter
	if c.MaxTokens.HasValue() {
		out = append(out, ParameterMaxTokens)
	}
	if c.Temperature.HasValue() {
		out = append(out, ParameterTemperature)
	}
	if c.TopP.HasValue() {
		out = append(out, ParameterTopP)
	}
	if c.TopK.HasValue() {
		out = append(out, ParameterTopK)
	}
	if c.ThinkingBudgetTokens.HasValue() {
		out = append(out, ParameterThinkingBudgetTokens)
	}
	if c.ReasoningEffort.HasValue() {
		out = append(out, ParameterReasoningEffort)
	}
	if c.ThinkingType.HasValue() {
		out = append(out, ParameterThinkingType)
	}
	if c.ThinkingDisplay.HasValue() {
		out = append(out, ParameterThinkingDisplay)
	}
	return out
}
