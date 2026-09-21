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

// EmbeddingProfileConfig is what an embedding profile of an OpenAI provider
// holds.
type EmbeddingProfileConfig struct {
	// Model is the name the service knows the embedding model by, such as
	// text-embedding-3-small.
	Model string `json:"model"`

	// Dimensions is the size of the vectors this profile produces.
	Dimensions int `json:"dimensions"`

	// SendDimensions asks the service for Dimensions with each request. Set it
	// for a model that can be asked for fewer dimensions than it produces by
	// default, such as the third generation of the OpenAI models. A service
	// that does not know the parameter refuses a request that holds it, so
	// leave it clear for every other model and state the size of that model in
	// Dimensions.
	SendDimensions bool `json:"sendDimensions,omitempty"`
}
