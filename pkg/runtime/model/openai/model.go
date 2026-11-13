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
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type OpenAIModel struct {
	client  openai.Client
	conf    *model.ProfileConfig
	options model.ModelOptions
}

func newModel(profile *model.ProfileConfig, options model.ModelOptions, opts ...option.RequestOption) *OpenAIModel {
	return &OpenAIModel{
		client:  openai.NewClient(opts...),
		conf:    profile,
		options: options,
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

func (m *OpenAIModel) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return resourceContentRenderMode(summary, location)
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
	if m.conf.ThinkingDisplay.Value() == thinkingDisplaySummarized {
		req.Reasoning.Summary = shared.ReasoningSummaryAuto
	}

	// Mesh replays the whole history, so OpenAI keeps no response. Each
	// reasoning item comes back with its encrypted content, which carries it
	// across requests without a stored response.
	req.Store = param.NewOpt(false)
	if isReasoningModel(m.conf.Model) {
		req.Include = []responses.ResponseIncludable{responses.ResponseIncludableReasoningEncryptedContent}
	}

	req.ToolChoice = responses.ResponseNewParamsToolChoiceUnion{
		OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptionsAuto),
	}

	req.ParallelToolCalls = param.NewOpt(true)

	// The OpenAI API holds a model to a shape through the text format of the
	// response. The answer is then one JSON document, unless the model calls a
	// tool first.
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
					Strict: param.NewOpt(true),
				},
			},
		}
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

	trace.SetModelUsage(ctx, model.CompleteModelUsage(ctx, m.options, normalizeUsage(resp, m.conf.Model, true)))
	// A response cut short may hold only reasoning, or a partial answer.
	if resp.Status == responses.ResponseStatusIncomplete {
		if resp.IncompleteDetails.Reason == "max_output_tokens" {
			return nil, fmt.Errorf("model response is incomplete: %s: %w", resp.IncompleteDetails.Reason, model.ErrOutputTokenLimit)
		}
		return nil, fmt.Errorf("model response is incomplete: %s", resp.IncompleteDetails.Reason)
	}

	if request.OutputSchema != nil && !callsTool(resp) {
		value, err := serializable.ReadRawJSON(strings.NewReader(resp.OutputText()))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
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
			v, err := serializable.ReadRawJSON(strings.NewReader(outputItem.Arguments))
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

	return response, nil
}

// callsTool reports whether a response calls a tool.
func callsTool(resp *responses.Response) bool {
	for _, outputItem := range resp.Output {
		if _, ok := outputItem.AsAny().(responses.ResponseFunctionToolCall); ok {
			return true
		}
	}
	return false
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
	modelID = baseModelID(modelID)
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
