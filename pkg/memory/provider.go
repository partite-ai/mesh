package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	mnemonicprovider "github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/backoff"
	mnemonicmodel "github.com/partite-ai/mnemonic/provider/model"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// modelProvider supplies the models that the memory engine asks for.
//
// The engine passes the model id from the scope of the work. That id is a model
// profile in the configuration database, and the profile says which provider to
// use and with what settings.
type modelProvider struct {
	config Configuration
}

var _ mnemonicmodel.Provider = (*modelProvider)(nil)

func (p *modelProvider) Model(ctx context.Context, s mnemonicmodel.Selection) (mnemonicmodel.Model, error) {
	if s.Model == "" {
		return nil, fmt.Errorf("memory: the scope of this %s work names no model profile", s.UsageType)
	}
	built, err := p.config.Model(ctx, s.Model)
	if err != nil {
		return nil, fmt.Errorf("memory: the model of profile %s: %w", s.Model, err)
	}
	return backoff.Model(&mnemonicModel{model: built}), nil
}

// A mnemonicModel is a model of the mesh, as the memory engine reads one.
//
// The engine supplies the instructions, the input, and the shape the answer
// must have. The first two become message parts, and the shape becomes the
// output schema of the request, which every mesh provider enforces.
type mnemonicModel struct {
	model model.Model
}

var _ mnemonicmodel.Model = (*mnemonicModel)(nil)

func (m *mnemonicModel) Ask(ctx context.Context, r *mnemonicmodel.Request, into any) (mnemonicmodel.Usage, error) {
	parts := make([]model.MessagePart, 0, 2)
	if r.Instructions != "" {
		parts = append(parts, model.NewSystemInstructionsPart("instructions", r.Instructions))
	}
	parts = append(parts, model.NewUserMessagePart(serializable.VString(r.Input)))

	response, err := m.model.HandleRequest(ctx, &model.Request{
		Parts:        parts,
		OutputSchema: modelOutputSchema(r.AnswerSchema),
	})
	if err != nil {
		return mnemonicmodel.Usage{}, memoryModelError(err)
	}

	for _, part := range response {
		structured, ok := part.(model.ModelResponsePartStructured)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(serializable.JsonMarshaller{Value: structured.GetStructuredOutput()})
		if err != nil {
			return mnemonicmodel.Usage{}, fmt.Errorf("encode the answer: %w", err)
		}
		if err := json.Unmarshal(encoded, into); err != nil {
			return mnemonicmodel.Usage{}, fmt.Errorf("read the answer: %w", err)
		}
		// The mesh model interface does not report a token count. The provider
		// writes what a call cost to the trace instead, so the memory engine
		// gets a zero usage here.
		return mnemonicmodel.Usage{}, nil
	}
	return mnemonicmodel.Usage{}, fmt.Errorf("model returned no answer in the shape the request asked for")
}

// memoryModelError turns a transient error of a mesh model into a rate limit,
// which the memory engine waits out and tries again. Any other error is
// returned as it is.
func memoryModelError(err error) error {
	var transient model.ModelError
	if !errors.As(err, &transient) || !transient.IsTransient() {
		return err
	}
	limit := &mnemonicprovider.RateLimit{Reason: "the model provider is busy", Err: err}
	var retryable model.RetryableModelError
	if errors.As(err, &retryable) {
		limit.After = max(time.Until(retryable.RetryAt()), 0)
	}
	return limit
}

// modelOutputSchema turns the shape the memory engine asks for into the output
// schema of a request to a model.
//
// Every field is required and no others are allowed, so a model returns exactly
// the fields that were asked for.
func modelOutputSchema(s mnemonicmodel.Schema) model.ToolSchema {
	return jsonSchema(map[string]any{
		"type":                 "object",
		"properties":           s.Fields,
		"required":             s.Fields.Names(),
		"additionalProperties": false,
	})
}

// jsonSchema adapts a plain map to the schema type a request needs.
type jsonSchema map[string]any

func (s jsonSchema) EncodeJSONSchema() map[string]any { return s }

// embeddingProvider supplies the embedder for one partition.
//
// A partition is one memory store, and the store names the embedding profile to
// use. A store without one is not embedded: its documents have no vector, and a
// recall over it searches words only.
type embeddingProvider struct {
	config Configuration
}

var _ embedding.Provider = (*embeddingProvider)(nil)

func (p *embeddingProvider) Embedders(ctx context.Context, s embedding.Selection) (embedding.Set, error) {
	store, err := p.config.Store(ctx, StoreID(s.Partition))
	if err != nil {
		return embedding.Set{}, fmt.Errorf("memory: read store %s: %w", s.Partition, err)
	}
	if store.EmbeddingProfileID == "" {
		return embedding.Set{}, nil
	}
	built, err := p.config.Embedder(ctx, store.EmbeddingProfileID)
	if err != nil {
		return embedding.Set{}, fmt.Errorf("memory: the embedder of store %s: %w", s.Partition, err)
	}
	return embedding.Set{Active: backoff.Embedder(&mnemonicEmbedder{embedder: built})}, nil
}

// A mnemonicEmbedder is an embedder of the mesh, as the memory engine reads one.
type mnemonicEmbedder struct {
	embedder model.Embedder
}

var _ embedding.Embedder = (*mnemonicEmbedder)(nil)

func (e *mnemonicEmbedder) Format() embedding.Format {
	format := e.embedder.Format()
	return embedding.Format{Model: format.Model, Dimensions: format.Dimensions}
}

func (e *mnemonicEmbedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	vectors, err := e.embedder.Embed(ctx, texts)
	if err != nil {
		return embedding.Result{}, memoryModelError(err)
	}
	return embedding.Result{Format: e.Format(), Vectors: vectors}, nil
}
