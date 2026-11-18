package openaicompatible

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/shared"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type OpenAIModel struct {
	client   openai.Client
	conf     *model.ProfileConfig
	sendTopK bool
	options  model.ModelOptions
}

// NewChatModel returns a model over the chat completions protocol at baseURL.
// An empty apiKey sends no Authorization header, and a nil httpClient uses the
// SDK's client. sendTopK controls whether a set TopK is sent as the top_k
// extension field, which not every service accepts.
func NewChatModel(baseURL, apiKey string, httpClient *http.Client, sendTopK bool, profile *model.ProfileConfig, options model.ModelOptions) model.Model {
	return &OpenAIModel{
		client:   openai.NewClient(clientOptions(baseURL, apiKey, httpClient)...),
		conf:     profile,
		sendTopK: sendTopK,
		options:  options,
	}
}

// maxResponseBytes bounds a response the endpoint sends. The SDK reads each
// response whole, and the endpoint is whatever the provider's config names.
const maxResponseBytes = 16 << 20

// clientOptions builds the options for a client at baseURL. openai.NewClient
// first applies defaults read from OPENAI_API_KEY, OPENAI_ORG_ID,
// OPENAI_PROJECT_ID, and OPENAI_BASE_URL. Those values belong to the real
// OpenAI account, not to a user-configured endpoint. The options run after the
// defaults, so they delete the headers the defaults set and replace the base
// URL. An empty apiKey sends no Authorization header.
func clientOptions(baseURL, apiKey string, httpClient *http.Client) []option.RequestOption {
	opts := []option.RequestOption{
		option.WithHeaderDel("Authorization"),
		option.WithHeaderDel("OpenAI-Organization"),
		option.WithHeaderDel("OpenAI-Project"),
		option.WithBaseURL(baseURL),
	}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	limited := http.Client{}
	if httpClient != nil {
		limited = *httpClient
	}
	limited.Transport = httptransport.LimitResponseBodies(limited.Transport, maxResponseBytes)
	opts = append(opts, option.WithHTTPClient(&limited))
	return opts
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

func (m *OpenAIModel) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return resourceContentRenderMode(summary, location)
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
		req.ReasoningEffort = shared.ReasoningEffort(string(m.conf.ReasoningEffort.Value()))
	}

	var reqOpts []option.RequestOption
	if m.sendTopK && m.conf.TopK.HasValue() {
		reqOpts = append(reqOpts, option.WithJSONSet("top_k", m.conf.TopK.Value()))
	}

	// OpenAI refuses parallel_tool_calls on a request with no tools.
	if len(encoder.toolDefs) > 0 {
		req.ParallelToolCalls = param.NewOpt(true)
	}

	// A service that speaks the OpenAI API holds a model to a shape through the
	// response format. The answer is then one JSON document, unless the model
	// calls a tool first.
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
					Strict: param.NewOpt(true),
				},
			},
		}
	}

	resp, err := m.client.Chat.Completions.New(ctx, req, reqOpts...)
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
			// Some services, Cerebras among them, put the reason at the top of
			// the body, where the SDK doesn't look for it.
			if aerr.RawJSON() == "" {
				if body, readErr := io.ReadAll(aerr.Response.Body); readErr == nil && len(body) > 0 {
					return nil, fmt.Errorf("%w: %s", err, body)
				}
			}
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, err
		}
		// The reply never arrived whole, or was not JSON. Asking again can fix it.
		return nil, model.NewProviderError(err)
	}
	trace.SetModelUsage(ctx, model.CompleteModelUsage(ctx, m.options, normalizeUsage(resp, m.conf.Model, m.options.ProviderType, true)))
	if len(resp.Choices) == 0 {
		return nil, model.NewProviderError(errors.New("model replied with no answer"))
	}

	// An answer the model did not finish is not taken, whatever it holds:
	// tool arguments or structured output cut short do not parse, and text
	// cut short is not the answer the model meant to give. Neither is
	// transient, because asking again gets the same answer.
	switch reason := resp.Choices[0].FinishReason; reason {
	case "length":
		return nil, fmt.Errorf("the model did not finish its answer: finish reason %s: %w", reason, model.ErrOutputTokenLimit)
	case "content_filter":
		return nil, fmt.Errorf("the model did not finish its answer: finish reason %s", reason)
	}

	if request.OutputSchema != nil && len(resp.Choices[0].Message.ToolCalls) == 0 {
		value, err := serializable.ReadRawJSON(strings.NewReader(resp.Choices[0].Message.Content))
		if err != nil {
			return nil, model.NewProviderError(fmt.Errorf("error reading structured output: %w", err))
		}
		return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
	}

	var response []model.ModelResponsePart
	if thinking, ok := reasoningOf(resp.Choices[0].Message); ok {
		response = append(response, thinking)
	}
	if resp.Choices[0].Message.Content != "" {
		response = append(response, modelResponseText{
			part: resp.Choices[0].Message,
		})
	}

	for _, toolCall := range resp.Choices[0].Message.ToolCalls {
		var input serializable.VMap
		v, err := serializable.ReadRawJSON(strings.NewReader(toolCall.Function.Arguments))
		if err != nil {
			return nil, model.NewProviderError(fmt.Errorf("error reading tool call arguments: %w", err))
		}
		m, ok := v.(serializable.VMap)
		if !ok {
			return nil, model.NewProviderError(fmt.Errorf("tool call arguments are %T, want an object", v))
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

// reasoningFields are the JSON members compatible services use for the
// reasoning of an answer. Fireworks writes the first, Cerebras the second.
var reasoningFields = []string{"reasoning_content", "reasoning"}

// reasoningOf reads the reasoning member of an answer, if the service sent
// one with text in it. A null or empty member is no reasoning.
func reasoningOf(msg openai.ChatCompletionMessage) (modelResponseThinking, bool) {
	for _, field := range reasoningFields {
		raw, ok := msg.JSON.ExtraFields[field]
		if !ok {
			continue
		}
		var text string
		if err := json.Unmarshal([]byte(raw.Raw()), &text); err != nil || text == "" {
			continue
		}
		return modelResponseThinking{field: field, text: text}, true
	}
	return modelResponseThinking{}, false
}
