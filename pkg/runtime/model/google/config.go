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

// EmbeddingProfileConfig is what an embedding profile of a Google provider
// holds.
type EmbeddingProfileConfig struct {
	// Model is the name the service knows the embedding model by, such as
	// gemini-embedding-001.
	Model string `json:"model"`

	// Dimensions is the size of the vectors this profile produces.
	Dimensions int `json:"dimensions"`

	// SendDimensions asks the service for Dimensions with each request, through
	// the output dimensionality of the call. Leave it clear for a model with a
	// size of its own, and state that size in Dimensions.
	SendDimensions bool `json:"sendDimensions,omitempty"`

	// TaskType tells the service what the embedding is for, such as
	// RETRIEVAL_DOCUMENT or SEMANTIC_SIMILARITY. It is optional, and the
	// service chooses when it is empty.
	TaskType string `json:"taskType,omitempty"`
}
