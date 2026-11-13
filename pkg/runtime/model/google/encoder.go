package google

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []*genai.FunctionDeclaration
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	resources               *model.Resources
	currentInputMessage     *genai.Content
	currentOutputMessage    *genai.Content
	messages                []*genai.Content
	// calls are the function calls replayed so far, by call ID, with the
	// order they were made in.
	calls map[string]replayedCall
	// responseOrder is the order of the call each function response answers.
	responseOrder map[*genai.Part]int
	err           error
}

func (e *partEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	var jsonSchema map[string]any
	if schema != nil {
		jsonSchema = schema.EncodeJSONSchema()
	}

	e.toolDefs = append(e.toolDefs, &genai.FunctionDeclaration{
		Name:                 name,
		Description:          description,
		ParametersJsonSchema: jsonSchema,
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
// refers to follows it, as its element, with media content as a part after
// it.
func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
	var de dataEncoder
	data.Encode(&de)
	if de.err != nil {
		e.err = de.err
		return
	}

	var parts []*genai.Part
	if de.value != "" {
		parts = append(parts, genai.NewPartFromText(de.value))
	}
	for _, handle := range model.ResourceHandles(data) {
		instruction, err := e.resources.RenderInstruction(handle, model.ResourceLocationInput)
		if text := model.ResourceElement(instruction, err); text != "" {
			parts = append(parts, genai.NewPartFromText(text))
		}
		if err == nil && instruction.Content != nil && !resource.IsText(instruction.Summary.MediaType) {
			parts = append(parts, &genai.Part{InlineData: &genai.Blob{MIMEType: normalized(instruction.Summary.MediaType), Data: instruction.Content}})
		}
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Parts = append(e.currentInputMessage.Parts, parts...)
	} else {
		var message genai.Content
		message.Parts = parts
		message.Role = "user"
		e.messages = append(e.messages, &message)
		e.currentInputMessage = &message
	}

	e.currentOutputMessage = nil
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	var googlePart *genai.Part
	switch part := part.(type) {
	case *modelResponseToolCall:
		googlePart = part.getGooglePart()
		// A function response names the function it answers, and the
		// result of a call carries only the call ID.
		if e.calls == nil {
			e.calls = make(map[string]replayedCall)
		}
		e.calls[part.id] = replayedCall{call: part, order: len(e.calls)}
	case modelResponsePart:
		googlePart = part.getGooglePart()
	default:
		e.err = fmt.Errorf("unsupported model response part type: %T", part)
		return
	}

	if e.currentOutputMessage != nil {
		e.currentOutputMessage.Parts = append(e.currentOutputMessage.Parts, googlePart)
	} else {
		var message genai.Content
		message.Parts = append(message.Parts, googlePart)
		message.Role = "model"
		e.messages = append(e.messages, &message)
		e.currentOutputMessage = &message
	}
	e.currentInputMessage = nil
}

// EncodeToolOutput writes a tool's output as a function response. Each value
// is text in a tag that names the call, which is how the model cites it, and a
// resource is shown by its element. Media is put in the response's parts, and
// its label says which part it is.
// The Gemini API ignores a part's display name, so a {"$ref": <display name>}
// in the output fails.
func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	values := make([]any, 0, len(output))
	var mediaParts []*genai.FunctionResponsePart
	for _, value := range output {
		ref, ok := value.(serializable.VReference)
		if !ok || ref.Type() != resource.ReferenceType {
			text, err := model.ToolOutputValueText(value)
			if err != nil {
				e.err = fmt.Errorf("failed to encode tool call output: %w", err)
				return
			}
			values = append(values, fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text))
			continue
		}
		instruction, err := e.resources.RenderInstruction(ref.ID(), model.ResourceLocationToolResult)
		text := model.ToolOutputResourceText(callID, instruction, err)
		mediaType := instruction.Summary.MediaType
		if err != nil || instruction.Content == nil || resource.IsText(mediaType) {
			if text != "" {
				values = append(values, text)
			}
			continue
		}
		mediaParts = append(mediaParts, &genai.FunctionResponsePart{
			InlineData: &genai.FunctionResponseBlob{MIMEType: normalized(mediaType), Data: instruction.Content},
		})
		values = append(values, strings.TrimSpace(fmt.Sprintf("%s [%s, media part %d of this response]", text, normalized(mediaType), len(mediaParts))))
	}
	var data any = values
	if len(values) == 1 {
		data = values[0]
	}

	// A function response names the call it answers, and Gemini 3.5 and
	// later reject one without the name. The name comes from the call, so a
	// result whose call is not in the history cannot be sent.
	call, ok := e.calls[callID]
	if !ok {
		e.err = fmt.Errorf("tool output for call %s has no call in the history", callID)
		return
	}
	var part genai.FunctionResponse
	part.ID = call.call.geminiID()
	part.Name = call.call.name

	part.Parts = mediaParts
	if isError {
		part.Response = map[string]any{
			"error": data,
		}
	} else {
		part.Response = map[string]any{
			"output": data,
		}
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Parts = e.insertFunctionResponse(e.currentInputMessage.Parts, &genai.Part{
			FunctionResponse: &part,
		}, call.order)
	} else {
		var message genai.Content
		message.Parts = e.insertFunctionResponse(nil, &genai.Part{
			FunctionResponse: &part,
		}, call.order)
		message.Role = "user"
		e.messages = append(e.messages, &message)
		e.currentInputMessage = &message
	}
	e.currentOutputMessage = nil
}

type replayedCall struct {
	call  *modelResponseToolCall
	order int
}

// insertFunctionResponse puts a function response among the parts of a user
// turn in the order of the calls the responses answer. Results arrive in the
// order the tools finished, and a model that sends no call IDs matches each
// response to its call by name and order.
func (e *partEncoder) insertFunctionResponse(parts []*genai.Part, response *genai.Part, order int) []*genai.Part {
	if e.responseOrder == nil {
		e.responseOrder = make(map[*genai.Part]int)
	}
	e.responseOrder[response] = order
	for i, existing := range parts {
		if other, ok := e.responseOrder[existing]; ok && other > order {
			return slices.Insert(parts, i, response)
		}
	}
	return append(parts, response)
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

func (e *partEncoder) CreateRequest(ctx context.Context) ([]*genai.Content, *genai.Content, error) {
	if e.err != nil {
		return nil, nil, e.err
	}

	var system []*genai.Part
	for _, part := range e.identityParts {
		system = append(system, genai.NewPartFromText(part))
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
		system = append(system, genai.NewPartFromText(sb.String()))
	}

	if len(e.taskInstructionsParts) > 0 {
		var sb strings.Builder
		sb.WriteString("<task_instructions>\n")
		for _, part := range e.taskInstructionsParts {
			sb.WriteString(part)
			sb.WriteString("\n\n")
		}
		sb.WriteString("</task_instructions>\n")
		system = append(system, genai.NewPartFromText(sb.String()))
	}

	return e.messages, &genai.Content{
		Parts: system,
	}, nil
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
	js, err := serializable.AppendRawJSON(nil, v)
	e.value = string(js)
	e.err = err
}
func (e *dataEncoder) Map(v serializable.VMap) {
	js, err := serializable.AppendRawJSON(nil, v)
	e.value = string(js)
	e.err = err
}

func (e *dataEncoder) Reference(v serializable.VReference) {
}

// Gemini takes up to 20 MB of inline data in a request.
const maxInlineBytes = 20 << 20

// resourceContentRenderMode is how Gemini renders content: images, audio,
// video, PDFs and text in a message, and text and the media a function
// response takes in a tool result, up to the inline data limit.
func resourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	mediaType := summary.MediaType
	if location == model.ResourceLocationToolResult {
		return model.DecideResourceContentRenderMode(summary, resource.IsText(mediaType) || takesInToolResult(mediaType), maxInlineBytes)
	}
	normalizedType := normalized(mediaType)
	takes := strings.HasPrefix(normalizedType, "image/") ||
		strings.HasPrefix(normalizedType, "audio/") ||
		strings.HasPrefix(normalizedType, "video/") ||
		normalizedType == "application/pdf" ||
		resource.IsText(mediaType)
	return model.DecideResourceContentRenderMode(summary, takes, maxInlineBytes)
}

// takesInToolResult reports whether a function response can hold media of a
// type in its parts.
func takesInToolResult(mediaType string) bool {
	switch normalized(mediaType) {
	case "image/png", "image/jpeg", "image/webp", "application/pdf":
		return true
	}
	return false
}

func normalized(mediaType string) string {
	n, err := resource.NormalizeMediaType(mediaType)
	if err != nil {
		return ""
	}
	return n
}
