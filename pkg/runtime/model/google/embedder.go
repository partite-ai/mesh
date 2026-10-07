package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"cloud.google.com/go/auth/credentials"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// GoogleEmbedder turns text into vectors through the Gemini API or Vertex AI.
type GoogleEmbedder struct {
	client *genai.Client
	conf   *model.EmbeddingProfileConfig
}

var _ model.Embedder = (*GoogleEmbedder)(nil)

// newEmbedder returns an embedder over the model an embedding profile names.
func newEmbedder(
	ctx context.Context,
	provider *ModelProviderConfig,
	profile *model.EmbeddingProfileConfig,
) (*GoogleEmbedder, error) {
	if profile.Model == "" {
		return nil, fmt.Errorf("embedding profile has no model")
	}
	if profile.Dimensions <= 0 {
		return nil, fmt.Errorf("embedding profile has %d dimensions, want a positive number", profile.Dimensions)
	}
	client, err := newClient(ctx, provider)
	if err != nil {
		return nil, err
	}
	return &GoogleEmbedder{client: client, conf: profile}, nil
}

func (e *GoogleEmbedder) GetConfig() any {
	return e.conf
}

func (e *GoogleEmbedder) Format() model.EmbeddingFormat {
	return model.EmbeddingFormat{Model: e.conf.Model, Dimensions: e.conf.Dimensions}
}

func (e *GoogleEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	contents := make([]*genai.Content, len(texts))
	for i, text := range texts {
		contents[i] = genai.NewContentFromText(text, genai.RoleUser)
	}

	config := &genai.EmbedContentConfig{}
	if e.conf.TaskType != "" {
		config.TaskType = e.conf.TaskType
	}
	if e.conf.SendDimensions {
		size := int32(e.conf.Dimensions)
		config.OutputDimensionality = &size
	}

	resp, err := e.client.Models.EmbedContent(ctx, e.conf.Model, contents, config)
	if err != nil {
		return nil, translateEmbeddingError(err)
	}
	if len(resp.Embeddings) != len(texts) {
		return nil, fmt.Errorf("%d vectors for %d texts", len(resp.Embeddings), len(texts))
	}

	// The service answers in the order it was asked.
	out := make([][]float32, len(texts))
	for i, embedding := range resp.Embeddings {
		if embedding == nil {
			return nil, fmt.Errorf("no vector for the text at index %d", i)
		}
		if len(embedding.Values) != e.conf.Dimensions {
			return nil, fmt.Errorf("%w: a vector of %d dimensions, want the %d the profile states",
				model.ErrDimensionMismatch, len(embedding.Values), e.conf.Dimensions)
		}
		out[i] = embedding.Values
	}
	return out, nil
}

// translateEmbeddingError turns an error of the API into one that a caller can
// act on: a fault of the service that may pass.
func translateEmbeddingError(err error) error {
	// The SDK returns APIError as a value, not a pointer.
	var aerr genai.APIError
	if !errors.As(err, &aerr) {
		return err
	}
	if aerr.Code == http.StatusTooManyRequests || aerr.Code >= 500 {
		return model.NewProviderError(err)
	}
	return err
}

// newClient returns the client of a provider, for the backend its configuration
// names.
func newClient(ctx context.Context, provider *ModelProviderConfig) (*genai.Client, error) {
	switch {
	case provider.Gemini != nil:
		client, err := genai.NewClient(ctx, &genai.ClientConfig{
			Backend: genai.BackendGeminiAPI,
			APIKey:  provider.Gemini.ApiKey,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create Gemini client: %w", err)
		}
		return client, nil
	case provider.Vertex != nil:
		creds, err := credentials.DetectDefault(&credentials.DetectOptions{
			Scopes:          []string{"https://www.googleapis.com/auth/cloud-platform"},
			CredentialsJSON: []byte(provider.Vertex.ServiceAccountKey),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to detect credentials: %w", err)
		}
		client, err := genai.NewClient(ctx, &genai.ClientConfig{
			Backend:     genai.BackendVertexAI,
			Project:     provider.Vertex.ProjectID,
			Location:    provider.Vertex.Location,
			Credentials: creds,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create Vertex client: %w", err)
		}
		return client, nil
	default:
		return nil, fmt.Errorf("no valid Google model provider configuration found")
	}
}
