package openai

import (
	"github.com/partite-ai/optional"
)

type ModelProviderConfig struct {
	ApiKey string `json:"apiKey"`
}

type ModelProfileConfig struct {
	Model           string                     `json:"model"`
	MaxTokens       optional.Optional[int]     `json:"maxTokens"`
	Temperature     optional.Optional[float64] `json:"temperature,omitzero"`
	TopP            optional.Optional[float64] `json:"topP,omitzero"`
	ReasoningEffort optional.Optional[string]  `json:"reasoningEffort,omitzero"`
}
