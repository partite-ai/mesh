package google

import (
	"github.com/partite-ai/optional"
)

type ModelProviderConfig struct {
	Gemini *GeminiApiConfig `json:"gemini,omitempty"`
	Vertex *VertexConfig    `json:"vertex,omitempty"`
}

type GeminiApiConfig struct {
	ApiKey string `json:"apiKey"`
}

type VertexConfig struct {
	ProjectID         string `json:"projectId"`
	Location          string `json:"location"`
	ServiceAccountKey string `json:"serviceAccountKey"`
}

type ModelProfileConfig struct {
	Model                string                     `json:"model"`
	MaxTokens            optional.Optional[int]     `json:"maxTokens"`
	Temperature          optional.Optional[float64] `json:"temperature,omitzero"`
	TopP                 optional.Optional[float64] `json:"topP,omitzero"`
	TopK                 optional.Optional[int]     `json:"topK,omitzero"`
	ThinkingBudgetTokens optional.Optional[int]     `json:"thinkingBudgetTokens,omitzero"`
}
