package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"golang.org/x/sync/errgroup"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

const (
	// cohereBatchSize is the maximum number of texts in one Cohere request.
	cohereBatchSize = 96
	// titanConcurrency is the maximum number of Titan requests in flight for
	// one Embed call. Titan takes one text for each request.
	titanConcurrency = 8
)

var (
	titanDimensions    = []int{256, 512, 1024}
	cohereV4Dimensions = []int{256, 512, 1024, 1536}
	cohereInputTypes   = []string{"search_document", "search_query", "classification", "clustering"}
)

// bedrockEmbedder turns text into vectors through InvokeModel.
type bedrockEmbedder struct {
	client  *bedrockruntime.Client
	profile *model.EmbeddingProfileConfig
	family  family
}

var _ model.Embedder = (*bedrockEmbedder)(nil)

// validateEmbeddingProfile applies the rules of the embedding family.
func validateEmbeddingProfile(profile *model.EmbeddingProfileConfig, f family) error {
	if profile.Dimensions <= 0 {
		return fmt.Errorf("embedding profile has %d dimensions, want a positive number", profile.Dimensions)
	}
	switch f {
	case familyTitanEmbedV2:
		if profile.TaskType != "" {
			return errors.New("Amazon Titan embeddings do not accept taskType")
		}
		if profile.SendDimensions && !slices.Contains(titanDimensions, profile.Dimensions) {
			return errors.New("Amazon Titan embeddings accept dimensions 256, 512, or 1024")
		}
		return nil
	}
	if profile.TaskType != "" && !slices.Contains(cohereInputTypes, profile.TaskType) {
		return errors.New("Cohere embeddings accept taskType search_document, search_query, classification, or clustering")
	}
	if f == familyCohereEmbedV3 && profile.SendDimensions {
		return errors.New("Cohere Embed v3 has a fixed size of 1024 dimensions")
	}
	if f == familyCohereEmbedV4 && profile.SendDimensions && !slices.Contains(cohereV4Dimensions, profile.Dimensions) {
		return errors.New("Cohere Embed v4 accepts dimensions 256, 512, 1024, or 1536")
	}
	return nil
}

func (e *bedrockEmbedder) GetConfig() any { return e.profile }

func (e *bedrockEmbedder) Format() model.EmbeddingFormat {
	return model.EmbeddingFormat{Model: e.profile.Model, Dimensions: e.profile.Dimensions}
}

func (e *bedrockEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	var out [][]float32
	var err error
	if e.family == familyTitanEmbedV2 {
		out, err = e.embedTitan(ctx, texts)
	} else {
		out, err = e.embedCohere(ctx, texts)
	}
	if err != nil {
		return nil, err
	}
	for _, v := range out {
		if len(v) != e.profile.Dimensions {
			return nil, fmt.Errorf("%w: a vector of %d dimensions, want the %d the profile states",
				model.ErrDimensionMismatch, len(v), e.profile.Dimensions)
		}
	}
	return out, nil
}

// embedTitan sends one request for each text, a few at the same time.
func (e *bedrockEmbedder) embedTitan(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(titanConcurrency)
	for i, text := range texts {
		group.Go(func() error {
			request := map[string]any{"inputText": text, "normalize": true}
			if e.profile.SendDimensions {
				request["dimensions"] = e.profile.Dimensions
			}
			var answer struct {
				Embedding []float32 `json:"embedding"`
			}
			if err := e.invoke(ctx, request, &answer); err != nil {
				return err
			}
			out[i] = answer.Embedding
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// embedCohere sends the texts in batches, one after the other. Each request
// asks Cohere to cut the end of a text that is too long, so that one long
// text does not fail the batch. Embed v3 names the end END, and Embed v4
// names it RIGHT.
func (e *bedrockEmbedder) embedCohere(ctx context.Context, texts []string) ([][]float32, error) {
	inputType := e.profile.TaskType
	if inputType == "" {
		inputType = "search_document"
	}
	out := make([][]float32, 0, len(texts))
	for batch := range slices.Chunk(texts, cohereBatchSize) {
		request := map[string]any{"texts": batch, "input_type": inputType, "embedding_types": []string{"float"}, "truncate": "END"}
		if e.family == familyCohereEmbedV4 {
			request["truncate"] = "RIGHT"
			if e.profile.SendDimensions {
				request["output_dimension"] = e.profile.Dimensions
			}
		}
		var answer struct {
			Embeddings struct {
				Float [][]float32 `json:"float"`
			} `json:"embeddings"`
		}
		if err := e.invoke(ctx, request, &answer); err != nil {
			return nil, err
		}
		if len(answer.Embeddings.Float) != len(batch) {
			return nil, fmt.Errorf("%d vectors for %d texts", len(answer.Embeddings.Float), len(batch))
		}
		out = append(out, answer.Embeddings.Float...)
	}
	return out, nil
}

func (e *bedrockEmbedder) invoke(ctx context.Context, request any, answer any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	output, err := e.client.InvokeModel(ctx, &bedrockruntime.InvokeModelInput{
		ModelId:     aws.String(e.profile.Model),
		Body:        body,
		ContentType: aws.String("application/json"),
		Accept:      aws.String("application/json"),
	})
	if err != nil {
		return awsError(err)
	}
	if err := json.Unmarshal(output.Body, answer); err != nil {
		return model.NewProviderError(fmt.Errorf("error reading the embedding answer: %w", err))
	}
	return nil
}
