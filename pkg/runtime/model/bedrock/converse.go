package bedrock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

// converseModel serves a chat model that is not a Claude model through the
// Converse API of bedrock-runtime.
type converseModel struct {
	client  *bedrockruntime.Client
	profile *model.ProfileConfig
	options model.ModelOptions
	// takesImagesInToolResults is set for a model that takes an image block
	// in a tool result: Amazon Nova, of the models Converse serves here.
	takesImagesInToolResults bool
}

func (m *converseModel) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, fmt.Errorf("Amazon Bedrock does not count tokens for %s", m.profile.Model)
}

func (m *converseModel) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return resourceContentRenderMode(summary, location, m.takesImagesInToolResults)
}

func (m *converseModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	encoder := converseEncoder{wireID: m.profile.Model, takesImagesInToolResults: m.takesImagesInToolResults}
	for _, part := range request.Parts {
		part.EncodeMessagePart(&encoder)
	}
	input, err := encoder.createInput()
	if err != nil {
		return nil, err
	}
	input.InferenceConfig = m.inferenceConfig()
	if request.OutputSchema != nil {
		if input.OutputConfig, err = outputConfig(request.OutputSchema); err != nil {
			return nil, err
		}
	}

	output, err := m.client.Converse(ctx, input)
	if err != nil {
		return nil, awsError(err)
	}
	trace.SetModelUsage(ctx, model.CompleteModelUsage(ctx, m.options, converseUsage(output, m.profile.Model)))
	parts, err := m.responseParts(output)
	if err != nil {
		return nil, err
	}
	if request.OutputSchema != nil && !callsTool(parts) {
		if err := structuredStopError(output.StopReason); err != nil {
			return nil, err
		}
		return structuredAnswer(parts)
	}
	return parts, nil
}

// outputConfig asks for an answer in the shape of schema. Only a model that
// accepts outputConfig can answer.
func outputConfig(schema model.ToolSchema) (*types.OutputConfig, error) {
	jsonSchema, err := model.JSONSchemaMap(schema)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(jsonSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to encode JSON schema: %w", err)
	}
	return &types.OutputConfig{TextFormat: &types.OutputFormat{
		Type: types.OutputFormatTypeJsonSchema,
		Structure: &types.OutputFormatStructureMemberJsonSchema{Value: types.JsonSchemaDefinition{
			Name:   aws.String("response"),
			Schema: aws.String(string(encoded)),
		}},
	}}, nil
}

func callsTool(parts []model.ModelResponsePart) bool {
	for _, part := range parts {
		if _, ok := part.(converseToolUse); ok {
			return true
		}
	}
	return false
}

// structuredStopError reports a stop reason that leaves no complete structured
// answer. A filtered answer does not wrap ErrOutputTokenLimit, because a new
// try does not help.
func structuredStopError(reason types.StopReason) error {
	switch reason {
	case types.StopReasonMaxTokens:
		return fmt.Errorf("model returned no answer in the shape the request asked for: stop reason %s: %w", reason, model.ErrOutputTokenLimit)
	case types.StopReasonContentFiltered, types.StopReasonGuardrailIntervened:
		return fmt.Errorf("model returned no answer in the shape the request asked for: stop reason %s", reason)
	}
	return nil
}

// structuredAnswer reads the text of an answer to a request with an output
// schema as one JSON document. Some models on Amazon Bedrock accept the output
// configuration but do not hold the answer to it, and put text before or after
// the JSON. The read starts at the first "{" and stops after one JSON value.
func structuredAnswer(parts []model.ModelResponsePart) ([]model.ModelResponsePart, error) {
	var text strings.Builder
	for _, part := range parts {
		if part, ok := part.(converseText); ok {
			text.WriteString(part.text)
		}
	}
	_, document, found := strings.Cut(text.String(), "{")
	if !found {
		return nil, model.NewProviderError(errors.New("error reading structured output: the answer has no JSON object"))
	}
	value, err := serializable.ReadJSON(strings.NewReader("{" + document))
	if err != nil {
		return nil, model.NewProviderError(fmt.Errorf("error reading structured output: %w", err))
	}
	return []model.ModelResponsePart{model.NewStructuredOutputPart(value)}, nil
}

// inferenceConfig returns the settings of the profile, or nil if the profile
// sets none.
func (m *converseModel) inferenceConfig() *types.InferenceConfiguration {
	var config types.InferenceConfiguration
	set := false
	if m.profile.MaxTokens.HasValue() {
		config.MaxTokens = aws.Int32(int32(m.profile.MaxTokens.Value()))
		set = true
	}
	if m.profile.Temperature.HasValue() {
		config.Temperature = aws.Float32(float32(m.profile.Temperature.Value()))
		set = true
	}
	if m.profile.TopP.HasValue() {
		config.TopP = aws.Float32(float32(m.profile.TopP.Value()))
		set = true
	}
	if !set {
		return nil
	}
	return &config
}

// awsError turns an AWS answer into a provider.HTTPStatusError. It marks a
// throttle as a rate limit, and a server error, a model timeout, or a model
// error as a provider error, so that the caller can try again. A model timeout
// (408) and a model error (424) are failures of the model, not answers about
// the request.
func awsError(err error) error {
	var responseErr *awshttp.ResponseError
	if !errors.As(err, &responseErr) {
		return err
	}
	status := responseErr.HTTPStatusCode()
	statusErr := &provider.HTTPStatusError{StatusCode: status, Message: err.Error()}
	switch {
	case status == http.StatusTooManyRequests:
		return model.NewRateLimitError(statusErr, time.Now().Add(10*time.Second))
	case status == http.StatusRequestTimeout, status == http.StatusFailedDependency, status >= 500:
		return model.NewProviderError(statusErr)
	}
	return statusErr
}

// converseUsage builds the usage record of an answer. Converse does not count
// cache reads and cache writes in inputTokens. The mesh counts them in
// InputTokens, so the record adds them. Converse leaves out a cache count of
// zero.
func converseUsage(output *bedrockruntime.ConverseOutput, requestedModel string) model.ModelUsage {
	record := model.ModelUsage{ModelName: requestedModel, Metadata: model.ResponseMetadata{Version: 1, RequestedModel: requestedModel}}
	if output.StopReason != "" {
		record.Metadata.FinishReasons = []string{string(output.StopReason)}
	}
	usage := output.Usage
	if usage == nil {
		return record
	}
	u := &record.Usage
	read, write := int64(aws.ToInt32(usage.CacheReadInputTokens)), int64(aws.ToInt32(usage.CacheWriteInputTokens))
	u.CacheReadTokens, u.CacheWriteTokens = &read, &write
	if usage.OutputTokens != nil {
		u.OutputTokens = aws.Int64(int64(*usage.OutputTokens))
	}
	if usage.InputTokens != nil {
		u.InputTokens = aws.Int64(int64(*usage.InputTokens) + read + write)
	}
	if u.InputTokens != nil && u.OutputTokens != nil {
		u.TotalTokens = aws.Int64(*u.InputTokens + *u.OutputTokens)
	}
	record.Metadata.UsageComplete = true
	return record
}

// responseParts reads the text, tool use, and reasoning blocks of an answer.
func (m *converseModel) responseParts(output *bedrockruntime.ConverseOutput) ([]model.ModelResponsePart, error) {
	message, ok := output.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return nil, model.NewProviderError(errors.New("model replied with no message"))
	}
	var parts []model.ModelResponsePart
	for _, block := range message.Value.Content {
		switch block := block.(type) {
		case *types.ContentBlockMemberText:
			if block.Value != "" {
				parts = append(parts, converseText{text: block.Value})
			}
		case *types.ContentBlockMemberToolUse:
			input, err := toolInput(block.Value)
			if err != nil {
				return nil, model.NewProviderError(fmt.Errorf("error reading tool call arguments: %w", err))
			}
			parts = append(parts, converseToolUse{id: aws.ToString(block.Value.ToolUseId), name: aws.ToString(block.Value.Name), input: input})
		case *types.ContentBlockMemberReasoningContent:
			if text, ok := block.Value.(*types.ReasoningContentBlockMemberReasoningText); ok {
				parts = append(parts, converseReasoning{
					text:      aws.ToString(text.Value.Text),
					signature: aws.ToString(text.Value.Signature),
					wireID:    m.profile.Model,
				})
			}
		}
	}
	return parts, nil
}

// toolInput reads the input of a tool use block. A block with no input has
// an empty input.
func toolInput(block types.ToolUseBlock) (serializable.VMap, error) {
	if block.Input == nil {
		return serializable.NewMap(), nil
	}
	encoded, err := block.Input.MarshalSmithyDocument()
	if err != nil {
		return nil, err
	}
	value, err := serializable.ReadJSON(bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	input, ok := value.(serializable.VMap)
	if !ok {
		return nil, fmt.Errorf("tool call arguments are %T, want an object", value)
	}
	return input, nil
}
