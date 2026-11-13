package anthropic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type AnthropicModel struct {
	client  anthropic.Client
	rules   Rules
	options model.ModelOptions
	conf    *model.ProfileConfig
}

// opts is empty in the binary; tests pass option.WithBaseURL.
func newModel(apiKey string, profile *model.ProfileConfig, options model.ModelOptions, opts ...option.RequestOption) *AnthropicModel {
	return NewModel(newClient(apiKey, opts...), RulesFor(profile.Model), profile, options)
}

// httpClient matches the SDK's default client, which WithoutEnvironmentDefaults
// leaves out: a server that never sends response headers fails the request.
var httpClient = func() *http.Client {
	t := httptransport.New()
	t.ResponseHeaderTimeout = 10 * time.Minute
	return &http.Client{Transport: t}
}()

// newClient returns a client that sends apiKey. anthropic.NewClient otherwise
// reads the base URL, credentials, profiles and extra headers from the
// environment of the process. Those belong to whoever runs the binary, not to
// the configured provider.
func newClient(apiKey string, opts ...option.RequestOption) anthropic.Client {
	return anthropic.NewClient(append([]option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithHTTPClient(httpClient),
		option.WithAPIKey(apiKey),
	}, opts...)...)
}

// NewModel returns a model that sends the profile's requests with client and
// follows the rules of a Claude model.
func NewModel(client anthropic.Client, rules Rules, profile *model.ProfileConfig, options model.ModelOptions) *AnthropicModel {
	return &AnthropicModel{
		client:  client,
		rules:   rules,
		conf:    profile,
		options: options,
	}
}

func (m *AnthropicModel) GetConfig() any {
	return m.conf
}

func (m *AnthropicModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	var encoder partEncoder
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}
	req, err := encoder.CreateRequest(ctx)
	if err != nil {
		return 0, err
	}
	resp, err := m.client.Messages.CountTokens(ctx, anthropic.MessageCountTokensParams{
		Messages: req.Messages,
		Model:    anthropic.Model(m.conf.Model),
	})
	if err != nil {
		return 0, err
	}
	return int(resp.InputTokens), nil
}

func (m *AnthropicModel) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return resourceContentRenderMode(summary, location)
}

func (m *AnthropicModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	encoder := partEncoder{takesToolChanges: m.rules.TakesToolChanges()}
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	req, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}
	req.Model = anthropic.Model(m.conf.Model)
	req.MaxTokens = int64(m.conf.MaxTokens.Value())

	// The Anthropic API holds a model to a shape through the format of the
	// output. The answer is then one JSON document in the text of the message,
	// unless the model calls a tool first.
	if request.OutputSchema != nil {
		jsonSchema, err := model.JSONSchemaMap(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		req.OutputConfig.Format = anthropic.JSONOutputFormatParam{Schema: jsonSchema}
	}

	if m.conf.Temperature.HasValue() {
		req.Temperature = param.NewOpt(m.conf.Temperature.Value())
	}
	if m.conf.TopP.HasValue() {
		req.TopP = param.NewOpt(m.conf.TopP.Value())
	}
	if m.conf.TopK.HasValue() {
		req.TopK = param.NewOpt(int64(m.conf.TopK.Value()))
	}
	if m.conf.ReasoningEffort.HasValue() {
		req.OutputConfig.Effort = anthropic.OutputConfigEffort(string(m.conf.ReasoningEffort.Value()))
	}
	thinking, showsUpdates := thinkingParam(m.conf)
	req.Thinking = thinking
	var requestOpts []option.RequestOption
	if encoder.addsTools {
		requestOpts = append(requestOpts, option.WithHeaderAdd("anthropic-beta", inlineToolsBeta))
	}
	if showsUpdates {
		requestOpts = append(requestOpts, option.WithHeaderAdd("anthropic-beta", thinkingDisplayUpdatesBeta))
	}
	streamResp := m.client.Messages.NewStreaming(ctx, req, requestOpts...)
	defer streamResp.Close()

	var message anthropic.Message
	for streamResp.Next() {
		message.Accumulate(streamResp.Current())
	}
	if len(message.RawJSON()) > 0 {
		usage := normalizeUsage(&message, m.conf.Model, true, streamResp.Err() == nil)
		trace.SetModelUsage(ctx, model.CompleteModelUsage(ctx, m.options, usage))
	}

	if err := streamResp.Err(); err != nil {
		var aerr *anthropic.Error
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
		} else if strings.Contains(err.Error(), "overloaded_error") {
			// Anthropic SDK sems broken, the error is just a string
			return nil, model.NewRateLimitError(err, time.Now().Add(10*time.Second))
		}

		if strings.Contains(err.Error(), "invalid_request_error") {
			log.Error(ctx, "Anthropic invalid request error", "error", err, "model", m.conf.Model,
				"messages", len(req.Messages), "system_blocks", len(req.System), "tools", len(req.Tools))
		}
		return nil, fmt.Errorf("error streaming response: %w", err)
	}

	// An answer the model did not finish is not taken, whatever it holds: a
	// tool call cut short arrives with no arguments, and text cut short is
	// not the answer the model meant to give.
	switch message.StopReason {
	case anthropic.StopReasonMaxTokens:
		return nil, fmt.Errorf("the model did not finish its answer: stop reason %s: %w", message.StopReason, model.ErrOutputTokenLimit)
	case anthropic.StopReasonRefusal, anthropic.StopReasonModelContextWindowExceeded:
		return nil, fmt.Errorf("the model did not finish its answer: stop reason %s", message.StopReason)
	}

	if request.OutputSchema != nil && message.StopReason != anthropic.StopReasonToolUse {
		part, err := structuredOutputOf(message)
		if err != nil {
			return nil, err
		}
		return []model.ModelResponsePart{part}, nil
	}

	// When only progress updates come back with text, every non-empty
	// thinking block is one, so it reads as a message to the user.
	thinkingReadsAsMessages := returnsOnlyProgressUpdates(m.conf)

	var response []model.ModelResponsePart
	for _, content := range message.Content {
		contentParam := content.ToParam()
		switch {
		case contentParam.OfText != nil:
			response = append(response, modelResponseText{
				block: contentParam,
			})
		case contentParam.OfToolUse != nil:
			var input serializable.VMap
			if raw := content.AsToolUse().Input; len(raw) > 0 {
				v, err := serializable.ReadRawJSON(bytes.NewReader(raw))
				if err != nil {
					return nil, err
				}
				m, ok := v.(serializable.VMap)
				if !ok {
					return nil, fmt.Errorf("expected VMap, got %T", v)
				}
				input = m
			}
			response = append(response, &modelResponseToolCall{
				id:    contentParam.OfToolUse.ID,
				name:  contentParam.OfToolUse.Name,
				input: input,
			})
		case contentParam.OfThinking != nil && thinkingReadsAsMessages && contentParam.OfThinking.Thinking != "":
			response = append(response, modelResponseProgressUpdate{
				block: contentParam,
			})
		case contentParam.OfThinking != nil:
			response = append(response, modelResponseThinking{
				block: contentParam,
			})
		default:
			response = append(response, modelResponseOtherBlock{
				union: contentParam,
			})
		}
	}

	return response, nil
}

// structuredOutputOf reads the answer of a request that named an output schema.
// The answer is the text of the message.
func structuredOutputOf(message anthropic.Message) (model.ModelResponsePart, error) {
	var text strings.Builder
	for _, content := range message.Content {
		if content.Type == "text" {
			text.WriteString(content.AsText().Text)
		}
	}
	if text.Len() == 0 {
		return nil, fmt.Errorf("model returned no answer in the shape the request asked for")
	}
	v, err := serializable.ReadRawJSON(strings.NewReader(text.String()))
	if err != nil {
		return nil, fmt.Errorf("error reading structured output: %w", err)
	}
	return model.NewStructuredOutputPart(v), nil
}

// inlineToolsBeta lets a request add tools mid-conversation, each defined in
// the message that adds it.
const inlineToolsBeta = "inline-tools-2026-09-15"

// noToolChangeModels are the models that take no tools added
// mid-conversation, by the start of their IDs. The Models API reports no
// capability for it, and models released after Claude Opus 4.8 take them,
// Claude Sonnet 5 aside, so the list names the ones that do not.
var noToolChangeModels = []string{
	"claude-3",
	"claude-haiku-4",
	"claude-sonnet-4",
	"claude-sonnet-5",
	"claude-opus-4-1",
	"claude-opus-4-2", // Claude Opus 4, whose IDs are dated, such as claude-opus-4-20250514
	"claude-opus-4-5",
	"claude-opus-4-6",
	"claude-opus-4-7",
}

func takesToolChanges(modelID string) bool {
	for _, prefix := range noToolChangeModels {
		if strings.HasPrefix(modelID, prefix) {
			return false
		}
	}
	return true
}
