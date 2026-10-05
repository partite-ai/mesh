package model

import (
	"context"
	"errors"
)

// ErrDimensionMismatch marks an embedder error for a vector whose size is
// not the profile's dimensions. provider.Registry.ProbeEmbedder reports it as
// a rejection of the profile, not as unverified.
var ErrDimensionMismatch = errors.New("the vector has a different size from the profile's dimensions")

// EmbeddingParameter names one optional setting of an embedding profile
// that some providers accept and others reject. dimensions and
// sendDimensions are accepted by every provider and have no value here.
type EmbeddingParameter string

const EmbeddingParameterTaskType EmbeddingParameter = "taskType"

// EmbeddingFormat is the model that produced an embedding and the number of
// dimensions it produced.
//
// A comparison runs only between two embeddings of one format, so whatever
// stores an embedding stores the format beside it.
type EmbeddingFormat struct {
	// Model names the model that produced the embedding.
	Model string

	// Dimensions is the size of each vector of this format.
	Dimensions int
}

// An Embedder turns text into vectors.
//
// A model provider supplies one for each of its embedding profiles. Not every
// provider serves an embedding model, so a provider type that serves none
// supplies no embedder.
type Embedder interface {
	// Format is the model and the size that this embedder produces. It holds
	// for the life of the embedder, and it is read before the embedder is
	// called: what holds an embedding finds the records of one format by that
	// format, rather than by embedding something to find out.
	Format() EmbeddingFormat

	// Embed returns one vector for each text, in the order the texts were
	// given. Each vector holds Format().Dimensions dimensions.
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// EmbeddingProfileConfig is what an embedding profile holds, for every provider
// type that embeds. The JSON names are the ones the rows already hold.
type EmbeddingProfileConfig struct {
	// Model is the name the service knows the embedding model by.
	Model string `json:"model"`

	// Dimensions is the size of the vectors this profile produces.
	Dimensions int `json:"dimensions"`

	// SendDimensions asks the service for Dimensions with each request.
	SendDimensions bool `json:"sendDimensions,omitempty"`

	// TaskType tells the service what the embedding is for. Only Google
	// accepts it; another provider rejects a value.
	TaskType string `json:"taskType,omitempty"`
}
