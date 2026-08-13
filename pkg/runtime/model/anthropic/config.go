package anthropic

import (
	"github.com/partite-ai/optional"
)

type ModelProviderConfig struct {
	ApiKey string `json:"apiKey"`
}

type ModelProfileConfig struct {
	Model                string                     `json:"model"`
	MaxTokens            int                        `json:"maxTokens"`
	Temperature          optional.Optional[float64] `json:"temperature,omitzero"`
	TopP                 optional.Optional[float64] `json:"topP,omitzero"`
	TopK                 optional.Optional[int]     `json:"topK,omitzero"`
	ThinkingBudgetTokens optional.Optional[int]     `json:"thinkingBudgetTokens,omitzero"`
}
