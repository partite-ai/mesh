package openaicompatible

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/shared"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []openai.ChatCompletionToolParam
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	resources               *model.Resources
	currentInputMessage     *openai.ChatCompletionUserMessageParam
	currentOutputMessage    *openai.ChatCompletionAssistantMessageParam
	// pendingReasoning is the reasoning of the answer being replayed. It
	// goes on the next assistant message, which the text or tool call part
	// of the same answer creates.
	pendingReasoning map[string]any
	messages         []openai.ChatCompletionMessageParamUnion
	err              error
}

func (e *partEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	var jsonSchema map[string]any
	if schema == nil {
		jsonSchema = map[string]any{
			"type": "object",
		}
	} else {
		jsonSchema = schema.EncodeJSONSchema()
	}

	e.toolDefs = append(e.toolDefs, openai.ChatCompletionToolParam{
		Function: shared.FunctionDefinitionParam{
			Name:        name,
			Parameters:  jsonSchema,
			Description: param.NewOpt(description),
		},
	})
}

func (e *partEncoder) EncodeIdentityPart(id string) {
	e.identityParts = append(e.identityParts, id)
}

func (e *partEncoder) EncodeTaskInstructionsPart(text string) {
	e.taskInstructionsParts = append(e.taskInstructionsParts, text)
}

// EncodeConversationHistoryPart writes what was said in the conversation as a
// block of the user message that holds the input. A turn is what was said to
// the agent, so it enters the prompt at the standing of what was said.
func (e *partEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	if len(turns) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(
		model.RenderConversationHistoryXML(turns)))
}

// EncodeMemoryPart writes what a recall found as a block of the user message
// that holds the input it was recalled for. A record is distilled from what was
// said to the agent, so it enters the prompt at the standing of what was said
// and not at the standing of an instruction.
func (e *partEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	if len(records) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(model.RenderMemoriesXML(description, records)))
}

// EncodeUserPromptPart writes a part of the turn's input. Each resource it
// refers to follows it, as its element and, for a resource whose bytes mesh
// holds, its content.
func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.pendingReasoning = nil
	e.currentOutputMessage = nil

	var de dataEncoder
	data.Encode(&de)
	if de.err != nil {
		e.err = de.err
		return
	}

	var contents []openai.ChatCompletionContentPartUnionParam
	if de.value != "" {
		contents = append(contents, textPart(de.value))
	}
	for _, handle := range model.ResourceHandles(data) {
		held, ok := e.resources.Resource(handle)
		if !ok {
			contents = append(contents, textPart(model.UnknownResourceElement(handle)))
			continue
		}
		shown, err := e.resources.ShowInInput(held, contentLimits)
		if err != nil {
			e.err = err
			return
		}
		contents = append(contents, textPart(shown.Element))
		if shown.Content != nil {
			contents = append(contents, contentPart(held, shown.Content))
		}
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Content.OfArrayOfContentParts = append(e.currentInputMessage.Content.OfArrayOfContentParts, contents...)
		return
	}
	message := &openai.ChatCompletionUserMessageParam{Role: "user"}
	message.Content.OfArrayOfContentParts = contents
	e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
		OfUser: message,
	})
	e.currentInputMessage = message
}

// outputMessage returns the assistant message of the reply being replayed,
// and starts one if the reply has none yet. The reasoning, text and tool
// calls of one reply all go on this one message.
func (e *partEncoder) outputMessage() *openai.ChatCompletionAssistantMessageParam {
	if e.currentOutputMessage == nil {
		e.currentOutputMessage = &openai.ChatCompletionAssistantMessageParam{
			Role: "assistant",
		}
		if e.pendingReasoning != nil {
			e.currentOutputMessage.SetExtraFields(e.pendingReasoning)
			e.pendingReasoning = nil
		}
		e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
			OfAssistant: e.currentOutputMessage,
		})
	}
	e.currentInputMessage = nil
	return e.currentOutputMessage
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	switch part := part.(type) {
	case modelResponseThinking:
		e.pendingReasoning = map[string]any{part.field: part.text}
	case modelResponsePart:
		// The stored message also holds the tool calls of the reply. Those
		// come back as tool call parts of their own, so only the text is
		// taken here.
		e.outputMessage().Content.OfString = param.NewOpt(part.getOpenAIPart().Content)
	case *modelResponseToolCall:
		argsText, err := serializable.AppendJSON(nil, part.input)
		if err != nil {
			e.err = err
			return
		}
		msg := e.outputMessage()
		msg.ToolCalls = append(msg.ToolCalls, openai.ChatCompletionMessageToolCallParam{
			ID: part.GetToolCallID(),
			Function: openai.ChatCompletionMessageToolCallFunctionParam{
				Name:      part.GetToolName(),
				Arguments: string(argsText),
			},
		})
	default:
		e.err = fmt.Errorf("unsupported model response part type: %T", part)
	}
}

func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	// A tool result ends the reply before it and any user message.
	e.pendingReasoning = nil
	e.currentInputMessage = nil
	e.currentOutputMessage = nil

	text, err := e.resources.ToolOutputText(output)
	if err != nil {
		e.err = err
		return
	}
	message := fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text)
	if isError {
		message = "ERROR: " + text
	}
	e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
		OfTool: &openai.ChatCompletionToolMessageParam{
			ToolCallID: callID,
			Content: openai.ChatCompletionToolMessageParamContentUnion{
				OfString: param.NewOpt(message),
			},
		},
	})
}

func (e *partEncoder) EncodeResources(resources *model.Resources) {
	e.resources = resources
}

func (e *partEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	e.systemInstructionsParts = append(e.systemInstructionsParts, systemInstructionsPart{
		SectionName: sectionName,
		Text:        text,
	})
}

func (e *partEncoder) CreateRequest(ctx context.Context) ([]openai.ChatCompletionMessageParamUnion, error) {
	if e.err != nil {
		return nil, e.err
	}

	var system []openai.ChatCompletionMessageParamUnion
	for _, part := range e.identityParts {
		system = append(system, openai.ChatCompletionMessageParamUnion{
			OfDeveloper: &openai.ChatCompletionDeveloperMessageParam{
				Content: openai.ChatCompletionDeveloperMessageParamContentUnion{
					OfString: param.NewOpt(part),
				},
			},
		})
	}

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
		system = append(system, openai.ChatCompletionMessageParamUnion{
			OfDeveloper: &openai.ChatCompletionDeveloperMessageParam{
				Content: openai.ChatCompletionDeveloperMessageParamContentUnion{
					OfString: param.NewOpt(sb.String()),
				},
			},
		})
	}

	if len(e.taskInstructionsParts) > 0 {
		var sb strings.Builder
		sb.WriteString("<task_instructions>\n")
		for _, part := range e.taskInstructionsParts {
			sb.WriteString(part)
			sb.WriteString("\n\n")
		}
		sb.WriteString("</task_instructions>\n")
		system = append(system, openai.ChatCompletionMessageParamUnion{
			OfDeveloper: &openai.ChatCompletionDeveloperMessageParam{
				Content: openai.ChatCompletionDeveloperMessageParamContentUnion{
					OfString: param.NewOpt(sb.String()),
				},
			},
		})
	}

	return append(system, e.messages...), nil
}

type systemInstructionsPart struct {
	SectionName string
	Text        string
}

type dataEncoder struct {
	value string
	err   error
}

func (e *dataEncoder) String(v string) {
	e.value = v
}
func (e *dataEncoder) Bool(v bool) {
	e.value = fmt.Sprint(v)
}
func (e *dataEncoder) Int(v int) {
	e.value = fmt.Sprint(v)
}
func (e *dataEncoder) Float(v float64) {
	e.value = fmt.Sprint(v)
}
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

func (e *dataEncoder) Reference(v serializable.VReference) {
}

// Images up to 20 MB and files up to 32 MB, as OpenAI takes them. Other
// providers may take less, and say so in their reply.
const (
	maxImageBytes = 20 << 20
	maxFileBytes  = 32 << 20
)

// contentLimits is what a model behind the chat completions API can be shown
// in a message.
var contentLimits = model.ContentLimits{
	Takes: func(mediaType string) bool {
		return isImage(mediaType) || isPDF(mediaType) || resource.IsText(mediaType)
	},
	Fits: func(content *resource.Content) bool {
		switch {
		case isImage(content.MimeType):
			return len(content.Blob) <= maxImageBytes
		case isPDF(content.MimeType):
			return len(content.Blob) <= maxFileBytes
		}
		return true
	},
}

func isImage(mediaType string) bool {
	switch normalized(mediaType) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

func isPDF(mediaType string) bool {
	return normalized(mediaType) == "application/pdf"
}

func normalized(mediaType string) string {
	n, err := resource.NormalizeMediaType(mediaType)
	if err != nil {
		return ""
	}
	return n
}

func textPart(text string) openai.ChatCompletionContentPartUnionParam {
	return openai.ChatCompletionContentPartUnionParam{
		OfText: &openai.ChatCompletionContentPartTextParam{Text: text},
	}
}

// contentPart is content as the part a message holds it in.
func contentPart(held *resource.Resource, content *resource.Content) openai.ChatCompletionContentPartUnionParam {
	switch {
	case isImage(content.MimeType):
		return openai.ChatCompletionContentPartUnionParam{
			OfImageURL: &openai.ChatCompletionContentPartImageParam{
				ImageURL: openai.ChatCompletionContentPartImageImageURLParam{URL: dataURL(content)},
			},
		}
	case isPDF(content.MimeType):
		return openai.ChatCompletionContentPartUnionParam{
			OfFile: &openai.ChatCompletionContentPartFileParam{
				File: openai.ChatCompletionContentPartFileFileParam{
					FileData: param.NewOpt(dataURL(content)),
					Filename: param.NewOpt(cmp.Or(held.Name, held.Handle+".pdf")),
				},
			},
		}
	case resource.IsText(content.MimeType):
		return textPart(content.Text)
	}
	return textPart(model.CannotShowContent(content.MimeType))
}

func dataURL(content *resource.Content) string {
	return "data:" + normalized(content.MimeType) + ";base64," + base64.StdEncoding.EncodeToString(content.Blob)
}

type tokenCountEncoder struct {
	tiktoken tokenizer.Codec
	overhead int
	count    int
}

func (e *tokenCountEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	// Do nothing we only want to count chat parts, not system message
}

func (e *tokenCountEncoder) EncodeIdentityPart(id string) {
	// Do nothing we only want to count chat parts, not system message
}

func (e *tokenCountEncoder) EncodeTaskInstructionsPart(text string) {
	// Do nothing we only want to count chat parts, not system message
}

// EncodeConversationHistoryPart counts what was said in the way the encoder
// above writes it: one block of the user message that holds the input.
func (e *tokenCountEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	if len(turns) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(
		model.RenderConversationHistoryXML(turns)))
}

// EncodeMemoryPart counts what a recall found in the way the encoder above
// writes it: one block of the user message that holds the input.
func (e *tokenCountEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	if len(records) == 0 {
		return
	}
	e.EncodeUserPromptPart(serializable.VString(model.RenderMemoriesXML(description, records)))
}

func (e *tokenCountEncoder) EncodeUserPromptPart(data serializable.Value) {
	var de dataEncoder
	data.Encode(&de)

	if de.value != "" {
		count, err := e.tiktoken.Count(de.value)
		if err != nil {
			return
		}
		e.count += count + e.overhead
	}
}

func (e *tokenCountEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	var responseText string
	switch part := part.(type) {
	case modelResponseThinking:
		responseText += part.text
	case modelResponsePart:
		responseText += part.getOpenAIPart().Content
	case *modelResponseToolCall:
		v, err := serializable.AppendJSON(nil, part.input)
		if err != nil {
			return
		}
		responseText += string(v)
		responseText += part.GetToolName()
	}
	count, err := e.tiktoken.Count(responseText)
	if err != nil {
		return
	}
	e.count += count + e.overhead
}

func (e *tokenCountEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	if isError {
		errorMessages := make([]string, len(output))
		for i, v := range output {
			var de dataEncoder
			v.Encode(&de)
			if de.err != nil {
				return
			}

			errorMessages[i] = de.value
		}

		errorMessage := "ERROR: " + strings.Join(errorMessages, ", ")

		count, err := e.tiktoken.Count(errorMessage)
		if err != nil {
			return
		}
		e.count += count + e.overhead
		return
	}

	var outItem serializable.Value
	if len(output) == 1 {
		outItem = output[0]
	} else {
		outItem = serializable.NewList(output...)
	}

	var de dataEncoder
	outItem.Encode(&de)
	if de.err != nil {
		return
	}

	message := fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, de.value)
	count, err := e.tiktoken.Count(message)
	if err != nil {
		return
	}
	e.count += count + e.overhead
}

func (e *tokenCountEncoder) EncodeResources(resources *model.Resources) {
	// Do nothing we only want to count chat parts, not system message
}

func (e *tokenCountEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	// Do nothing we only want to count chat parts, not system message
}
