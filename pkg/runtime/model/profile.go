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
)

// AllParameters lists every parameter, in the order the API shows them.
var AllParameters = []Parameter{
	ParameterMaxTokens,
	ParameterTemperature,
	ParameterTopP,
	ParameterTopK,
	ParameterThinkingBudgetTokens,
	ParameterReasoningEffort,
}

// ReasoningEffort is the effort a reasoning model spends. The set is open;
// each provider accepts its own values. Known values: none, minimal, low,
// medium, high, xhigh, max.
type ReasoningEffort string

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
	return out
}
