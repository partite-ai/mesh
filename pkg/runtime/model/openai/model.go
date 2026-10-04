package openai

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/openai/openai-go/shared"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type OpenAIModel struct {
	client openai.Client
	conf   *model.ProfileConfig
}

func newModel(profile *model.ProfileConfig, opts ...option.RequestOption) *OpenAIModel {
	return &OpenAIModel{
		client: openai.NewClient(opts...),
		conf:   profile,
	}
}

func (m *OpenAIModel) GetConfig() any {
	return m.conf
}

func (m *OpenAIModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	codec, err := tokenizer.ForModel(tokenizer.Model(m.conf.Model))
	if err != nil {
		codec, err = tokenizer.Get(tokenizer.O200kBase)
		if err != nil {
			return 0, err
		}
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
	encoder := partEncoder{cacheBreakpoints: takesCacheBreakpoints(m.conf.Model)}
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	reqInput, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}

	var req responses.ResponseNewParams
	req.Input = reqInput
	if !encoder.cacheBreakpoints {
		key, err := encoder.promptCacheKey()
		if err != nil {
			return nil, err
		}
		req.PromptCacheKey = param.NewOpt(key)
	}
	req.Tools = encoder.toolDefs
	req.Model = m.conf.Model
	if m.conf.MaxTokens.HasValue() {
		req.MaxOutputTokens = param.NewOpt(int64(m.conf.MaxTokens.Value()))
	}

	if m.conf.Temperature.HasValue() {
		req.Temperature = param.NewOpt(m.conf.Temperature.Value())
	}

	if m.conf.TopP.HasValue() {
		req.TopP = param.NewOpt(m.conf.TopP.Value())
	}

	if m.conf.ReasoningEffort.HasValue() {
		req.Reasoning.Effort = shared.ReasoningEffort(string(m.conf.ReasoningEffort.Value()))
	}

	req.ToolChoice = responses.ResponseNewParamsToolChoiceUnion{
		OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptionsAuto),
	}

	req.ParallelToolCalls = param.NewOpt(true)

	// The OpenAI API holds a model to a shape through the text format of the
	// response. The answer is then one JSON document and no tool call.
	if request.OutputSchema != nil {
		jsonSchema, err := model.JSONSchemaMap(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		req.Text = responses.ResponseTextConfigParam{
			Format: responses.ResponseFormatTextConfigUnionParam{
				OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
					Name:   structuredOutputName,
					Schema: jsonSchema,
				},
			},
		}
		req.Tools = nil
		req.ToolChoice = responses.ResponseNewParamsToolChoiceUnion{}
		req.ParallelToolCalls = param.Opt[bool]{}
	}

	resp, err := m.client.Responses.New(ctx, req)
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
		value, err := serializable.ReadJSON(strings.NewReader(resp.OutputText()))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		trace.SetModelUsage(ctx, resp.Usage.InputTokens, resp.Usage.OutputTokens, resp.Model, resp.Usage)
		return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
	}

	var response []model.ModelResponsePart
	for _, outputItem := range resp.Output {
		switch outputItem.AsAny().(type) {
		case responses.ResponseOutputMessage:
			response = append(response, modelResponseText{
				part: outputItem,
			})
		case responses.ResponseFunctionToolCall:
			var input serializable.VMap
			v, err := serializable.ReadJSON(strings.NewReader(outputItem.Arguments))
			if err != nil {
				return nil, err
			}
			m, ok := v.(serializable.VMap)
			if !ok {
				return nil, fmt.Errorf("expected VMap, got %T", v)
			}
			input = m

			response = append(response, &modelResponseToolCall{
				id:    outputItem.CallID,
				name:  outputItem.Name,
				input: input,
				item:  &outputItem,
			})
		case responses.ResponseReasoningItem:
			response = append(response, modelResponseThinking{
				part: outputItem,
			})
		default:
			response = append(response, modelResponseOtherBlock{
				part: outputItem,
			})
		}
	}

	trace.SetModelUsage(ctx, resp.Usage.InputTokens, resp.Usage.OutputTokens, resp.Model, resp.Usage)

	return response, nil
}

// structuredOutputName names the response format of a request with an output
// schema. The API requires a name and does nothing else with it.
const structuredOutputName = "response"

// noCacheBreakpointModels are the models that take no explicit cache
// breakpoints, by the start of their IDs: every model before GPT-5.6. Those
// cache on fixed intervals of the prefix instead.
var noCacheBreakpointModels = []string{
	"gpt-3",
	"gpt-4",
	"chatgpt-",
	"o1",
	"o3",
	"o4",
	"codex-",
	"gpt-5-",
	"gpt-5.1",
	"gpt-5.2",
	"gpt-5.3",
	"gpt-5.4",
	"gpt-5.5",
}

func takesCacheBreakpoints(modelID string) bool {
	if modelID == "gpt-5" {
		return false
	}
	for _, prefix := range noCacheBreakpointModels {
		if strings.HasPrefix(modelID, prefix) {
			return false
		}
	}
	return true
}
