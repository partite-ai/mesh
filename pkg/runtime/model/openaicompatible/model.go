package openaicompatible

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/shared"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	base "github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type OpenAIModel struct {
	client openai.Client
	conf   *base.ModelProfileConfig
}

func NewModel(
	provider *ModelProviderConfig,
	profile *base.ModelProfileConfig,
) *OpenAIModel {
	var opts []option.RequestOption
	if provider.ApiToken.HasValue() {
		opts = append(opts, option.WithAPIKey(provider.ApiToken.Value()))
	}
	opts = append(opts, option.WithBaseURL(provider.URL))
	client := openai.NewClient(
		opts...,
	)
	return &OpenAIModel{
		client: client,
		conf:   profile,
	}
}

func (m *OpenAIModel) GetConfig() any {
	return m.conf
}

func (m *OpenAIModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	if err != nil {
		return 0, err
	}

	var encoder tokenCountEncoder
	encoder.tiktoken = codec
	encoder.overhead = 3
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}

	return encoder.count, nil
}

func (m *OpenAIModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	var encoder partEncoder
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	reqInput, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}

	var req openai.ChatCompletionNewParams
	req.Messages = reqInput
	req.Tools = encoder.toolDefs
	req.Model = m.conf.Model
	if m.conf.MaxTokens.HasValue() {
		req.MaxCompletionTokens = param.NewOpt(int64(m.conf.MaxTokens.Value()))
	}

	if m.conf.Temperature.HasValue() {
		req.Temperature = param.NewOpt(m.conf.Temperature.Value())
	}

	if m.conf.TopP.HasValue() {
		req.TopP = param.NewOpt(m.conf.TopP.Value())
	}

	if m.conf.ReasoningEffort.HasValue() {
		req.ReasoningEffort = shared.ReasoningEffort(m.conf.ReasoningEffort.Value())
	}

	req.ParallelToolCalls = param.NewOpt(true)

	// A service that speaks the OpenAI API holds a model to a shape through the
	// response format. The answer is then one JSON document and no tool call.
	if request.OutputSchema != nil {
		jsonSchema, err := model.JSONSchemaMap(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   structuredOutputName,
					Schema: jsonSchema,
				},
			},
		}
		req.Tools = nil
		req.ParallelToolCalls = param.Opt[bool]{}
	}

	resp, err := m.client.Chat.Completions.New(ctx, req)
	if err != nil {
		var aerr *openai.Error
		if errors.As(err, &aerr) {
			switch aerr.StatusCode {
			case http.StatusTooManyRequests:
				retryAfter := aerr.Response.Header.Get("retry-after")
				if retryAfter != "" {
					retrySeconds, parseErr := strconv.ParseInt(retryAfter, 10, 64)
					if parseErr == nil {
						return nil, model.NewRateLimitError(err, time.Now().Add(time.Duration(retrySeconds)*time.Second))
					}
				}
				return nil, model.NewProviderError(err)
			default:
				if aerr.StatusCode >= 500 {
					return nil, model.NewProviderError(err)
				}
			}
		}
		return nil, err
	}

	if request.OutputSchema != nil {
		if len(resp.Choices) == 0 {
			return nil, fmt.Errorf("model returned no answer in the shape the request asked for")
		}
		value, err := serializable.ReadJSON(strings.NewReader(resp.Choices[0].Message.Content))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
	}

	var response []model.ModelResponsePart
	if resp.Choices[0].Message.Content != "" {
		response = append(response, modelResponseText{
			part: resp.Choices[0].Message,
		})
	}

	for _, toolCall := range resp.Choices[0].Message.ToolCalls {
		var input serializable.VMap
		v, err := serializable.ReadJSON(strings.NewReader(toolCall.Function.Arguments))
		if err != nil {
			return nil, err
		}
		m, ok := v.(serializable.VMap)
		if !ok {
			return nil, fmt.Errorf("expected VMap, got %T", v)
		}
		input = m

		response = append(response, &modelResponseToolCall{
			id:    toolCall.ID,
			name:  toolCall.Function.Name,
			input: input,
		})
	}

	return response, nil
}

// structuredOutputName names the response format of a request with an output
// schema. The API requires a name and does nothing else with it.
const structuredOutputName = "response"
