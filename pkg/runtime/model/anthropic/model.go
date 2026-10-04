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

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type AnthropicModel struct {
	client anthropic.Client
	conf   *model.ProfileConfig
}

// opts is empty in the binary; tests pass option.WithBaseURL.
func newModel(provider *ModelProviderConfig, profile *model.ProfileConfig, opts ...option.RequestOption) *AnthropicModel {
	client := anthropic.NewClient(append([]option.RequestOption{option.WithAPIKey(provider.ApiKey)}, opts...)...)
	return &AnthropicModel{
		client: client,
		conf:   profile,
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

func (m *AnthropicModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	// A request held to an output schema offers only the tool that gives the
	// answer, so it adds none.
	encoder := partEncoder{takesToolChanges: takesToolChanges(m.conf.Model) && request.OutputSchema == nil}
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	req, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}
	req.Model = anthropic.Model(m.conf.Model)
	req.MaxTokens = int64(m.conf.MaxTokens.Value())

	// The Anthropic API holds a model to a shape through a tool it must call.
	// The one tool is the answer, so the request offers no other tool and the
	// choice names it.
	if request.OutputSchema != nil {
		tool, err := structuredOutputTool(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		req.Tools = []anthropic.ToolUnionParam{tool}
		req.ToolChoice = anthropic.ToolChoiceUnionParam{
			OfTool: &anthropic.ToolChoiceToolParam{Name: structuredOutputToolName},
		}
		// Thinking and a forced tool choice cannot both be set.
		req.Thinking = anthropic.ThinkingConfigParamUnion{}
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
	if m.conf.ThinkingBudgetTokens.HasValue() && request.OutputSchema == nil {
		req.Thinking = anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{
				BudgetTokens: int64(m.conf.ThinkingBudgetTokens.Value()),
			},
		}
	}
	var requestOpts []option.RequestOption
	if encoder.addsTools {
		requestOpts = append(requestOpts, option.WithHeaderAdd("anthropic-beta", inlineToolsBeta))
	}
	streamResp := m.client.Messages.NewStreaming(ctx, req, requestOpts...)
	defer streamResp.Close()

	var message anthropic.Message
	for streamResp.Next() {
		message.Accumulate(streamResp.Current())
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
			json, _ := req.MarshalJSON()
			log.Error(ctx, "Anthropic invalid request error", "error", err, "request_json", string(json))
		}
		return nil, fmt.Errorf("error streaming response: %w", err)
	}

	if request.OutputSchema != nil {
		part, err := structuredOutputOf(message)
		if err != nil {
			return nil, err
		}
		trace.SetModelUsage(ctx, message.Usage.InputTokens, message.Usage.OutputTokens, string(message.Model), message.Usage)
		return []model.ModelResponsePart{part}, nil
	}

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
				v, err := serializable.ReadJSON(bytes.NewReader(raw))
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

	trace.SetModelUsage(ctx, message.Usage.InputTokens, message.Usage.OutputTokens, string(message.Model), message.Usage)

	return response, nil
}

// structuredOutputToolName is the tool that carries an answer in the shape a
// request asked for. The name is of no consequence to the caller: the answer
// comes back as a structured part.
const structuredOutputToolName = "respond"

// structuredOutputTool returns the one tool that a request with an output
// schema offers.
func structuredOutputTool(schema model.ToolSchema) (anthropic.ToolUnionParam, error) {
	inputSchema, err := toolInputSchema(schema.EncodeJSONSchema())
	if err != nil {
		return anthropic.ToolUnionParam{}, err
	}
	return anthropic.ToolUnionParam{
		OfTool: &anthropic.ToolParam{
			Name:        structuredOutputToolName,
			Description: param.NewOpt("Return the answer in the shape this tool describes."),
			InputSchema: inputSchema,
		},
	}, nil
}

// structuredOutputOf reads the answer of a request that named an output schema.
// The model was held to one tool, so a message that calls none did not answer.
func structuredOutputOf(message anthropic.Message) (model.ModelResponsePart, error) {
	for _, content := range message.Content {
		contentParam := content.ToParam()
		if contentParam.OfToolUse == nil {
			continue
		}
		raw := content.AsToolUse().Input
		if len(raw) == 0 {
			return model.NewStructuredOutputPart(serializable.NewMap()), nil
		}
		v, err := serializable.ReadJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		return model.NewStructuredOutputPart(v), nil
	}
	return nil, fmt.Errorf("model returned no answer in the shape the request asked for")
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
