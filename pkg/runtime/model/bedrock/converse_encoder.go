package bedrock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	smithydocument "github.com/aws/smithy-go/document"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// converseEncoder builds a Converse request from message parts. It writes
// the same text as the encoder of the openaicompatible package.
type converseEncoder struct {
	wireID                  string
	tools                   []types.Tool
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	resources               *model.Resources
	messages                []types.Message
	err                     error
}

type systemInstructionsPart struct {
	SectionName string
	Text        string
}

func (e *converseEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	var jsonSchema any = map[string]any{"type": "object"}
	if schema != nil {
		jsonSchema = schema.EncodeJSONSchema()
	}
	encoded, err := json.Marshal(jsonSchema)
	if err != nil {
		e.err = fmt.Errorf("failed to encode JSON schema: %w", err)
		return
	}
	doc, err := jsonDocument(encoded)
	if err != nil {
		e.err = err
		return
	}
	spec := types.ToolSpecification{
		Name:        aws.String(name),
		InputSchema: &types.ToolInputSchemaMemberJson{Value: doc},
	}
	if description != "" {
		spec.Description = aws.String(description)
	}
	e.tools = append(e.tools, &types.ToolMemberToolSpec{Value: spec})
}

func (e *converseEncoder) EncodeIdentityPart(id string) {
	e.identityParts = append(e.identityParts, id)
}

func (e *converseEncoder) EncodeTaskInstructionsPart(text string) {
	e.taskInstructionsParts = append(e.taskInstructionsParts, text)
}

func (e *converseEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	e.systemInstructionsParts = append(e.systemInstructionsParts, systemInstructionsPart{
		SectionName: sectionName,
		Text:        text,
	})
}

func (e *converseEncoder) EncodeResources(resources *model.Resources) {
	e.resources = resources
}

// EncodeConversationHistoryPart writes what was said in the conversation as a
// block of the user message that holds the input. A turn is what was said to
// the agent, so it enters the prompt at the standing of what was said.
func (e *converseEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	if len(turns) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(model.RenderConversationHistoryXML(turns)))
}

// EncodeMemoryPart writes what a recall found as a block of the user message
// that holds the input it was recalled for. A record is distilled from what
// was said to the agent, so it enters the prompt at the standing of what was
// said and not at the standing of an instruction.
func (e *converseEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	if len(records) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(model.RenderMemoriesXML(description, records)))
}

// EncodeUserPromptPart writes a part of the turn's input. Each resource it
// refers to follows it, as its element and, for a resource whose bytes mesh
// holds, its content.
func (e *converseEncoder) EncodeUserPromptPart(data serializable.Value) {
	var de dataEncoder
	data.Encode(&de)
	if de.err != nil {
		e.err = de.err
		return
	}

	var blocks []types.ContentBlock
	if de.value != "" {
		blocks = append(blocks, textBlock(de.value))
	}
	for _, handle := range model.ResourceHandles(data) {
		held, ok := e.resources.Resource(handle)
		if !ok {
			blocks = append(blocks, textBlock(model.UnknownResourceElement(handle)))
			continue
		}
		shown, err := e.resources.ShowInInput(held, converseContentLimits)
		if err != nil {
			e.err = err
			return
		}
		blocks = append(blocks, textBlock(shown.Element))
		if shown.Content != nil {
			blocks = append(blocks, contentBlock(shown.Content))
		}
	}
	e.add(types.ConversationRoleUser, blocks...)
}

// EncodeModelResponsePart writes a part of an earlier answer as a block of an
// assistant message. Bedrock rejects reasoning in the history of some models,
// so a reasoning part goes back only to the model that wrote it.
func (e *converseEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	switch part := part.(type) {
	case converseText:
		e.add(types.ConversationRoleAssistant, textBlock(part.text))
	case converseToolUse:
		encoded, err := serializable.AppendJSON(nil, part.input)
		if err != nil {
			e.err = err
			return
		}
		input, err := jsonDocument(encoded)
		if err != nil {
			e.err = err
			return
		}
		e.add(types.ConversationRoleAssistant, &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
			ToolUseId: aws.String(part.id),
			Name:      aws.String(part.name),
			Input:     input,
		}})
	case converseReasoning:
		if part.wireID != e.wireID {
			return
		}
		reasoning := types.ReasoningTextBlock{Text: aws.String(part.text)}
		if part.signature != "" {
			reasoning.Signature = aws.String(part.signature)
		}
		e.add(types.ConversationRoleAssistant, &types.ContentBlockMemberReasoningContent{
			Value: &types.ReasoningContentBlockMemberReasoningText{Value: reasoning},
		})
	default:
		e.err = fmt.Errorf("unsupported model response part type: %T", part)
	}
}

func (e *converseEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	text, err := e.resources.ToolOutputText(output)
	if err != nil {
		e.err = err
		return
	}
	message := fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text)
	result := types.ToolResultBlock{ToolUseId: aws.String(callID)}
	if isError {
		message = "ERROR: " + text
		result.Status = types.ToolResultStatusError
	}
	result.Content = []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: message}}
	e.add(types.ConversationRoleUser, &types.ContentBlockMemberToolResult{Value: result})
}

// add appends blocks to the last message if it has the role. Otherwise it
// starts a message. Converse wants user and assistant messages in turn, so
// the input parts and tool results between two answers share one user
// message, and the parts of one answer share one assistant message.
func (e *converseEncoder) add(role types.ConversationRole, blocks ...types.ContentBlock) {
	if len(blocks) == 0 {
		return
	}
	if n := len(e.messages); n > 0 && e.messages[n-1].Role == role {
		e.messages[n-1].Content = append(e.messages[n-1].Content, blocks...)
		return
	}
	e.messages = append(e.messages, types.Message{Role: role, Content: blocks})
}

// createInput returns the request for the parts. Identity, system
// instructions, and task instructions go to one system text block.
func (e *converseEncoder) createInput() (*bedrockruntime.ConverseInput, error) {
	if e.err != nil {
		return nil, e.err
	}
	input := &bedrockruntime.ConverseInput{
		ModelId:  aws.String(e.wireID),
		Messages: e.messages,
	}
	if system := e.systemText(); system != "" {
		input.System = []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: system}}
	}
	if len(e.tools) > 0 {
		input.ToolConfig = &types.ToolConfiguration{Tools: e.tools}
	}
	return input, nil
}

func (e *converseEncoder) systemText() string {
	system := append([]string(nil), e.identityParts...)

	if len(e.systemInstructionsParts) > 0 {
		var sb strings.Builder
		for _, part := range e.systemInstructionsParts {
			sb.WriteString("<")
			sb.WriteString(part.SectionName)
			sb.WriteString(">")
			sb.WriteString(part.Text)
			sb.WriteString("</")
			sb.WriteString(part.SectionName)
			sb.WriteString(">\n")
		}
		system = append(system, sb.String())
	}

	if len(e.taskInstructionsParts) > 0 {
		var sb strings.Builder
		sb.WriteString("<task_instructions>\n")
		for _, part := range e.taskInstructionsParts {
			sb.WriteString(part)
			sb.WriteString("\n\n")
		}
		sb.WriteString("</task_instructions>\n")
		system = append(system, sb.String())
	}

	return strings.Join(system, "\n\n")
}

// jsonDocument turns JSON into a document for a Converse request. The
// document encoder writes map keys in sorted order, so the same JSON gives the
// same bytes. Each number stays as its JSON text, so no number loses
// precision.
func jsonDocument(encoded []byte) (document.Interface, error) {
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return document.NewLazyDocument(withDocumentNumbers(value)), nil
}

// withDocumentNumbers replaces each json.Number in a decoded JSON value with
// a document number. The document encoder writes a json.Number as a string.
func withDocumentNumbers(value any) any {
	switch value := value.(type) {
	case json.Number:
		return smithydocument.Number(value)
	case map[string]any:
		for k, v := range value {
			value[k] = withDocumentNumbers(v)
		}
	case []any:
		for i, v := range value {
			value[i] = withDocumentNumbers(v)
		}
	}
	return value
}

type dataEncoder struct {
	value string
	err   error
}

func (e *dataEncoder) String(v string) { e.value = v }
func (e *dataEncoder) Bool(v bool)     { e.value = fmt.Sprint(v) }
func (e *dataEncoder) Int(v int)       { e.value = fmt.Sprint(v) }
func (e *dataEncoder) Float(v float64) { e.value = fmt.Sprint(v) }
func (e *dataEncoder) List(v serializable.VList) {
	js, err := serializable.AppendJSON(nil, v)
	e.value = string(js)
	e.err = err
}
func (e *dataEncoder) Map(v serializable.VMap) {
	js, err := serializable.AppendJSON(nil, v)
	e.value = string(js)
	e.err = err
}
func (e *dataEncoder) Reference(v serializable.VReference) {}

// maxImageBytes is the largest image that Converse takes in a message.
const maxImageBytes = 3_932_160

// converseContentLimits is what a model behind Converse can be shown in a
// message: images and text.
var converseContentLimits = model.ContentLimits{
	Takes: func(mediaType string) bool {
		return imageFormat(mediaType) != "" || resource.IsText(mediaType)
	},
	Fits: func(content *resource.Content) bool {
		if imageFormat(content.MimeType) != "" {
			return len(content.Blob) <= maxImageBytes
		}
		return true
	},
}

// imageFormat returns the Converse image format of a media type, or an empty
// format if Converse takes no image of the type.
func imageFormat(mediaType string) types.ImageFormat {
	normalized, err := resource.NormalizeMediaType(mediaType)
	if err != nil {
		return ""
	}
	switch normalized {
	case "image/png":
		return types.ImageFormatPng
	case "image/jpeg":
		return types.ImageFormatJpeg
	case "image/gif":
		return types.ImageFormatGif
	case "image/webp":
		return types.ImageFormatWebp
	}
	return ""
}

func textBlock(text string) types.ContentBlock {
	return &types.ContentBlockMemberText{Value: text}
}

// contentBlock is content as the block a message holds it in.
func contentBlock(content *resource.Content) types.ContentBlock {
	if format := imageFormat(content.MimeType); format != "" {
		return &types.ContentBlockMemberImage{Value: types.ImageBlock{
			Format: format,
			Source: &types.ImageSourceMemberBytes{Value: content.Blob},
		}}
	}
	if resource.IsText(content.MimeType) {
		return textBlock(content.Text)
	}
	return textBlock(model.CannotShowContent(content.MimeType))
}
