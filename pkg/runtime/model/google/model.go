package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type GoogleModel struct {
	client  *genai.Client
	conf    *model.ProfileConfig
	options model.ModelOptions
}

func newModel(
	ctx context.Context,
	providerConfig *ModelProviderConfig,
	secrets provider.Secrets,
	profile *model.ProfileConfig,
	options model.ModelOptions,
) (*GoogleModel, error) {
	client, err := newClient(ctx, providerConfig, secrets)
	if err != nil {
		return nil, err
	}
	client, err = wrapUsageClient(ctx, client)
	if err != nil {
		return nil, err
	}
	return &GoogleModel{
		client:  client,
		conf:    profile,
		options: options,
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

func (m *GoogleModel) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return resourceContentRenderMode(summary, location)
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
	}
	// A tool with no declarations is not a tool, so a request without tools
	// sends none.
	if len(encoder.toolDefs) > 0 {
		config.Tools = []*genai.Tool{{FunctionDeclarations: encoder.toolDefs}}
		config.ToolConfig = &genai.ToolConfig{
			FunctionCallingConfig: &genai.FunctionCallingConfig{
				Mode: genai.FunctionCallingConfigModeAuto,
			},
		}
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

	config.ThinkingConfig = thinkingConfig(m.conf)

	// The Gemini API holds a model to a shape through the response schema. The
	// answer is then one JSON document, unless the model calls a function
	// first.
	if request.OutputSchema != nil {
		jsonSchema, err := model.JSONSchemaMap(request.OutputSchema)
		if err != nil {
			return nil, err
		}
		config.ResponseMIMEType = "application/json"
		config.ResponseJsonSchema = jsonSchema
	}

	ctx, capture := withUsageCapture(ctx)
	resp, err := m.client.Models.GenerateContent(ctx, m.conf.Model, contents, config)
	if err != nil {
		// The SDK returns APIError as a value, not a pointer.
		var aerr genai.APIError
		if errors.As(err, &aerr) {
			switch aerr.Code {
			case http.StatusTooManyRequests:
				if delay, ok := retryDelay(aerr); ok {
					return nil, model.NewRateLimitError(err, time.Now().Add(delay))
				}
				return nil, model.NewProviderError(err)
			default:
				if aerr.Code >= 500 {
					return nil, model.NewProviderError(err)
				}
			}
		}
		return nil, err
	}

	usage := normalizeUsage(resp, m.conf.Model, capture)
	usage.Metadata.RequestModalities = requestModalities(contents, systemContents)
	trace.SetModelUsage(ctx, model.CompleteModelUsage(ctx, m.options, usage))
	candidate, err := finishedCandidate(resp)
	if err != nil {
		return nil, err
	}

	if request.OutputSchema != nil && len(resp.FunctionCalls()) == 0 {
		value, err := serializable.ReadRawJSON(strings.NewReader(resp.Text()))
		if err != nil {
			return nil, fmt.Errorf("error reading structured output: %w", err)
		}
		return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
	}

	var response []model.ModelResponsePart
	for _, part := range candidate.Content.Parts {
		if part.Text != "" && !part.Thought {
			response = append(response, modelResponseText{
				part: part,
			})
		} else if part.FunctionCall != nil {
			var input serializable.VMap
			v, err := serializable.ReadRawDeserializedJSON(part.FunctionCall.Args)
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

	return response, nil
}

// thinkingConfig is the thinking a profile asks for, or nil for the model's
// default.
func thinkingConfig(conf *model.ProfileConfig) *genai.ThinkingConfig {
	var config genai.ThinkingConfig
	set := false
	if conf.ThinkingBudgetTokens.HasValue() {
		budget := int32(conf.ThinkingBudgetTokens.Value())
		config.ThinkingBudget = &budget
		set = true
	}
	if conf.ReasoningEffort.HasValue() {
		config.ThinkingLevel = genai.ThinkingLevel(strings.ToUpper(string(conf.ReasoningEffort.Value())))
		set = true
	}
	if conf.ThinkingDisplay.Value() == thinkingDisplaySummarized {
		config.IncludeThoughts = true
		set = true
	}
	if !set {
		return nil
	}
	return &config
}

// finishedCandidate is the answer of a response that finished. A blocked
// prompt has no candidate, and an answer cut short, blocked, or with a
// malformed function call did not finish.
func finishedCandidate(resp *genai.GenerateContentResponse) (*genai.Candidate, error) {
	if len(resp.Candidates) == 0 {
		if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" {
			return nil, fmt.Errorf("Gemini blocked the prompt: %s", resp.PromptFeedback.BlockReason)
		}
		return nil, errors.New("Gemini returned no answer")
	}
	candidate := resp.Candidates[0]
	switch candidate.FinishReason {
	case "", genai.FinishReasonUnspecified, genai.FinishReasonStop:
	case genai.FinishReasonMaxTokens:
		return nil, fmt.Errorf("Gemini did not finish the answer: %s: %w", candidate.FinishReason, model.ErrOutputTokenLimit)
	default:
		return nil, fmt.Errorf("Gemini did not finish the answer: %s", candidate.FinishReason)
	}
	if candidate.Content == nil {
		return nil, errors.New("Gemini returned an empty answer")
	}
	return candidate, nil
}

// outputTokens is what Gemini bills as output: it counts the thinking apart
// from the answer.
func outputTokens(usage *genai.GenerateContentResponseUsageMetadata) int64 {
	return int64(usage.CandidatesTokenCount) + int64(usage.ThoughtsTokenCount)
}

// retryDelay reads the delay a rate limit error asks for, from its RetryInfo
// detail.
func retryDelay(aerr genai.APIError) (time.Duration, bool) {
	for _, detail := range aerr.Details {
		if kind, _ := detail["@type"].(string); !strings.HasSuffix(kind, "google.rpc.RetryInfo") {
			continue
		}
		raw, _ := detail["retryDelay"].(string)
		delay, err := time.ParseDuration(raw)
		if err != nil {
			return 0, false
		}
		return delay, true
	}
	return 0, false
}
