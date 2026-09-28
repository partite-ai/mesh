package anthropic

import (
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
	var encoder partEncoder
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
	streamResp := m.client.Messages.NewStreaming(ctx, req)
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
			if contentParam.OfToolUse.Input != nil {
				v, err := serializable.ReadDeserializedJSON(contentParam.OfToolUse.Input)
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
	jsonSchema, err := model.JSONSchemaMap(schema)
	if err != nil {
		return anthropic.ToolUnionParam{}, err
	}
	var input anthropic.ToolInputSchemaParam
	input.Properties = jsonSchema["properties"]
	if required, ok := jsonSchema["required"].([]any); ok {
		names := make([]string, 0, len(required))
		for _, r := range required {
			if name, ok := r.(string); ok {
				names = append(names, name)
			}
		}
		input.Required = names
	}
	// Every other keyword of the schema, such as the description of the object
	// and additionalProperties, goes through as it is.
	extra := make(map[string]any, len(jsonSchema))
	for k, v := range jsonSchema {
		switch k {
		case "type", "properties", "required":
			continue
		}
		extra[k] = v
	}
	if len(extra) > 0 {
		input.ExtraFields = extra
	}
	return anthropic.ToolUnionParam{
		OfTool: &anthropic.ToolParam{
			Name:        structuredOutputToolName,
			Description: param.NewOpt("Return the answer in the shape this tool describes."),
			InputSchema: input,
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
		if contentParam.OfToolUse.Input == nil {
			return model.NewStructuredOutputPart(serializable.NewMap()), nil
		}
		v, err := serializable.ReadDeserializedJSON(contentParam.OfToolUse.Input)
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		return model.NewStructuredOutputPart(v), nil
	}
	return nil, fmt.Errorf("model returned no answer in the shape the request asked for")
}
