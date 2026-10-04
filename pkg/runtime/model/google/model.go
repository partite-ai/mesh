package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type GoogleModel struct {
	client *genai.Client
	conf   *model.ProfileConfig
}

func newModel(
	ctx context.Context,
	provider *ModelProviderConfig,
	profile *model.ProfileConfig,
) (*GoogleModel, error) {
	client, err := newClient(ctx, provider)
	if err != nil {
		return nil, err
	}
	return &GoogleModel{
		client: client,
		conf:   profile,
	}, nil
}

func (m *GoogleModel) GetConfig() any {
	return m.conf
}

func (m *GoogleModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	var encoder partEncoder
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}
	contents, _, err := encoder.CreateRequest(ctx)
	if err != nil {
		return 0, err
	}
	resp, err := m.client.Models.CountTokens(ctx, m.conf.Model, contents, &genai.CountTokensConfig{})
	if err != nil {
		return 0, err
	}
	return int(resp.TotalTokens), nil
}

func (m *GoogleModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	var encoder partEncoder
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	contents, systemContents, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}

	config := &genai.GenerateContentConfig{
		SystemInstruction: systemContents,
		Tools: []*genai.Tool{
			{
				FunctionDeclarations: encoder.toolDefs,
			},
		},
	}

	if m.conf.MaxTokens.HasValue() {
		config.MaxOutputTokens = int32(m.conf.MaxTokens.Value())
	}

	if m.conf.Temperature.HasValue() {
		t := float32(m.conf.Temperature.Value())
		config.Temperature = &t
	}

	if m.conf.TopP.HasValue() {
		t := float32(m.conf.TopP.Value())
		config.TopP = &t
	}

	if m.conf.TopK.HasValue() {
		t := float32(m.conf.TopK.Value())
		config.TopK = &t
	}

	if m.conf.ThinkingBudgetTokens.HasValue() {
		t := int32(m.conf.ThinkingBudgetTokens.Value())
		config.ThinkingConfig = &genai.ThinkingConfig{
			ThinkingBudget: &t,
		}
	}

	config.ToolConfig = &genai.ToolConfig{
		FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeAuto,
		},
	}

	// The Gemini API holds a model to a shape through the response schema. The
	// answer is then one JSON document and no function call, so the request
	// declares no tool.
	if request.OutputSchema != nil {
		jsonSchema, err := model.JSONSchemaMap(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		config.ResponseMIMEType = "application/json"
		config.ResponseJsonSchema = jsonSchema
		config.Tools = nil
		config.ToolConfig = nil
	}

	resp, err := m.client.Models.GenerateContent(ctx, m.conf.Model, contents, config)
	if err != nil {
		var aerr *genai.APIError
		if errors.As(err, &aerr) {
			switch aerr.Code {
			case http.StatusTooManyRequests:
				return nil, model.NewProviderError(err)
			default:
				if aerr.Code >= 500 {
					return nil, model.NewProviderError(err)
				}
			}
		}
		return nil, err
	}

	if request.OutputSchema != nil {
		value, err := serializable.ReadJSON(strings.NewReader(resp.Text()))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		trace.SetModelUsage(ctx, int64(resp.UsageMetadata.PromptTokenCount), int64(resp.UsageMetadata.CandidatesTokenCount), m.conf.Model, resp.UsageMetadata)
		return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
	}

	var response []model.ModelResponsePart
	for _, part := range resp.Candidates[0].Content.Parts {
		if part.Text != "" && !part.Thought {
			response = append(response, modelResponseText{
				part: part,
			})
		} else if part.FunctionCall != nil {
			var input serializable.VMap
			v, err := serializable.ReadDeserializedJSON(part.FunctionCall.Args)
			if err != nil {
				return nil, err
			}
			m, ok := v.(serializable.VMap)
			if !ok {
				return nil, fmt.Errorf("expected VMap, got %T", v)
			}
			input = m

			call := &modelResponseToolCall{
				id:               part.FunctionCall.ID,
				name:             part.FunctionCall.Name,
				input:            input,
				thoughtSignature: part.ThoughtSignature,
			}
			if call.id == "" {
				call.id = newCallID()
				call.generatedID = true
			}
			response = append(response, call)
		} else if part.Thought {
			response = append(response, modelResponseThinking{
				part: part,
			})
		} else {
			response = append(response, modelResponseOtherBlock{
				part: part,
			})
		}
	}

	trace.SetModelUsage(ctx, int64(resp.UsageMetadata.PromptTokenCount), int64(resp.UsageMetadata.CandidatesTokenCount), m.conf.Model, resp.UsageMetadata)

	return response, nil
}
