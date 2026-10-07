package openai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// OpenAIEmbedder turns text into vectors through the OpenAI API.
type OpenAIEmbedder struct {
	client openai.Client
	conf   *model.EmbeddingProfileConfig
}

var _ model.Embedder = (*OpenAIEmbedder)(nil)

// newEmbedder returns an embedder over the model an embedding profile names.
func newEmbedder(profile *model.EmbeddingProfileConfig, opts ...option.RequestOption) (*OpenAIEmbedder, error) {
	if profile.Model == "" {
		return nil, fmt.Errorf("embedding profile has no model")
	}
	if profile.Dimensions <= 0 {
		return nil, fmt.Errorf("embedding profile has %d dimensions, want a positive number", profile.Dimensions)
	}
	if profile.TaskType != "" {
		return nil, fmt.Errorf("an OpenAI embedding profile does not accept taskType")
	}
	return &OpenAIEmbedder{client: openai.NewClient(opts...), conf: profile}, nil
}

func (e *OpenAIEmbedder) GetConfig() any {
	return e.conf
}

func (e *OpenAIEmbedder) Format() model.EmbeddingFormat {
	return model.EmbeddingFormat{Model: e.conf.Model, Dimensions: e.conf.Dimensions}
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	req := openai.EmbeddingNewParams{
		Model: openai.EmbeddingModel(e.conf.Model),
		Input: openai.EmbeddingNewParamsInputUnion{
			OfArrayOfStrings: texts,
		},
	}
	if e.conf.SendDimensions {
		req.Dimensions = param.NewOpt(int64(e.conf.Dimensions))
	}

	resp, err := e.client.Embeddings.New(ctx, req)
	if err != nil {
		return nil, translateEmbeddingError(err)
	}
	if len(resp.Data) != len(texts) {
		return nil, fmt.Errorf("%d vectors for %d texts", len(resp.Data), len(texts))
	}

	// The service answers in the order it was asked, and gives the index of
	// each vector. The index is read rather than trusted to the order.
	out := make([][]float32, len(texts))
	for _, d := range resp.Data {
		if d.Index < 0 || int(d.Index) >= len(out) {
			return nil, fmt.Errorf("vector at index %d, want one below %d", d.Index, len(out))
		}
		vector := make([]float32, len(d.Embedding))
		for i, v := range d.Embedding {
			vector[i] = float32(v)
		}
		if len(vector) != e.conf.Dimensions {
			return nil, fmt.Errorf("%w: a vector of %d dimensions, want the %d the profile states",
				model.ErrDimensionMismatch, len(vector), e.conf.Dimensions)
		}
		out[d.Index] = vector
	}
	for i, v := range out {
		if v == nil {
			return nil, fmt.Errorf("no vector for the text at index %d", i)
		}
	}
	return out, nil
}

// translateEmbeddingError turns an error of the API into one that a caller can
// act on: a rate limit that names when to try again, and a fault of the service
// that may pass.
func translateEmbeddingError(err error) error {
	var aerr *openai.Error
	if !errors.As(err, &aerr) {
		return err
	}
	switch aerr.StatusCode {
	case http.StatusTooManyRequests:
		if retryAfter := aerr.Response.Header.Get("retry-after"); retryAfter != "" {
			if seconds, parseErr := strconv.ParseInt(retryAfter, 10, 64); parseErr == nil {
				return model.NewRateLimitError(err, time.Now().Add(time.Duration(seconds)*time.Second))
			}
		}
		return model.NewProviderError(err)
	default:
		if aerr.StatusCode >= 500 {
			return model.NewProviderError(err)
		}
	}
	return err
}
