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

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type AnthropicModel struct {
	client anthropic.Client
	conf   *ModelProfileConfig
}

func NewModel(
	provider *ModelProviderConfig,
	profile *ModelProfileConfig,
) *AnthropicModel {
	client := anthropic.NewClient(
		option.WithAPIKey(provider.ApiKey),
	)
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

func (m *AnthropicModel) HandleRequest(ctx context.Context, input []model.MessagePart) ([]model.ModelResponsePart, error) {
	trace.SetModelConfig(ctx, configuration.ModelProviderTypeAnthropic, m.conf)

	var encoder partEncoder
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}
	req, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}
	req.Model = anthropic.Model(m.conf.Model)
	req.MaxTokens = int64(m.conf.MaxTokens)

	if m.conf.Temperature.HasValue() {
		req.Temperature = param.NewOpt(m.conf.Temperature.Value())
	}
	if m.conf.TopP.HasValue() {
		req.TopP = param.NewOpt(m.conf.TopP.Value())
	}
	if m.conf.TopK.HasValue() {
		req.TopK = param.NewOpt(int64(m.conf.TopK.Value()))
	}
	if m.conf.ThinkingBudgetTokens.HasValue() {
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
