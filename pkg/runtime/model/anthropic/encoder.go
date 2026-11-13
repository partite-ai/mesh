package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []anthropic.ToolUnionParam
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	resources               *model.Resources
	messages                []anthropic.MessageParam
	currentAgentMessage     *anthropic.MessageParam
	currentUserMessage      *anthropic.MessageParam

	// takesToolChanges says the model takes tools added mid-conversation. The
	// caller sets it before encoding.
	takesToolChanges bool

	// addsTools says a tool was added mid-conversation, which needs
	// inlineToolsBeta.
	addsTools bool

	err error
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

	inputSchema, err := toolInputSchema(jsonSchema)
	if err != nil {
		e.err = fmt.Errorf("tool %s: %w", name, err)
		return
	}

	tool := &anthropic.ToolParam{
		Name:        name,
		Description: param.NewOpt(description),
		InputSchema: inputSchema,
	}
	if e.addsToolHere() {
		e.addTool(tool)
		return
	}
	e.toolDefs = append(e.toolDefs, anthropic.ToolUnionParam{OfTool: tool})
}

// addsToolHere reports whether a tool defined now is added mid-conversation:
// the model takes tool changes, and the definition follows a user message, as
// a system message must. Elsewhere a tool is added to the tool list.
func (e *partEncoder) addsToolHere() bool {
	if !e.takesToolChanges || len(e.messages) == 0 {
		return false
	}
	switch e.messages[len(e.messages)-1].Role {
	case anthropic.MessageParamRoleUser:
		return true
	case anthropic.MessageParamRoleSystem:
		// Another tool added at the same point.
		return true
	}
	return false
}

// addTool adds a tool mid-conversation, by a tool_addition block in a system
// message here that holds the whole definition. The tool list at the front of
// the prompt, and the cached prompt, stay as they were.
func (e *partEncoder) addTool(tool *anthropic.ToolParam) {
	definition, err := json.Marshal(tool)
	if err != nil {
		e.err = fmt.Errorf("tool %s: %w", tool.Name, err)
		return
	}
	e.addsTools = true

	block := param.Override[anthropic.ContentBlockParamUnion](toolAdditionBlock{
		Type: "tool_addition",
		Tool: toolDefinition{Type: "tool_definition", Definition: definition},
	})
	if last := &e.messages[len(e.messages)-1]; last.Role == anthropic.MessageParamRoleSystem {
		last.Content = append(last.Content, block)
		return
	}
	e.messages = append(e.messages, anthropic.MessageParam{Role: anthropic.MessageParamRoleSystem, Content: []anthropic.ContentBlockParamUnion{block}})
	e.currentUserMessage = nil
	e.currentAgentMessage = nil
}

// toolInputSchema returns a JSON schema as the input_schema of a tool. The SDK
// writes ExtraFields in Go map order, which changes from one request to the
// next, so the schema is marshalled here and passed whole. encoding/json sorts
// the keys of a map, and the values of a schema keep their own order.
func toolInputSchema(jsonSchema map[string]any) (anthropic.ToolInputSchemaParam, error) {
	raw, err := json.Marshal(jsonSchema)
	if err != nil {
		return anthropic.ToolInputSchemaParam{}, fmt.Errorf("marshal input schema: %w", err)
	}
	return param.Override[anthropic.ToolInputSchemaParam](json.RawMessage(raw)), nil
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
// refers to follows it, as its element, with media content as a native block
// after it.
func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
	var de dataEncoder
	data.Encode(&de)
	if de.err != nil {
		e.err = de.err
		return
	}

	blocks := []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(de.value)}
	for _, handle := range model.ResourceHandles(data) {
		instruction, err := e.resources.RenderInstruction(handle, model.ResourceLocationInput)
		if text := model.ResourceElement(instruction, err); text != "" {
			blocks = append(blocks, anthropic.NewTextBlock(text))
		}
		if err == nil && instruction.Content != nil && !resource.IsText(instruction.Summary.MediaType) {
			blocks = append(blocks, messageContentBlock(instruction.Summary.MediaType, instruction.Content))
		}
	}

	if e.currentUserMessage != nil {
		e.currentUserMessage.Content = append(e.currentUserMessage.Content, blocks...)
	} else {
		e.messages = append(e.messages, anthropic.NewUserMessage(blocks...))
		e.currentUserMessage = &e.messages[len(e.messages)-1]
	}
	e.currentAgentMessage = nil
}

func (e *partEncoder) EncodeModelResponsePart(p model.ModelResponsePart) {
	switch part := p.(type) {
	case modelResponsePart:
		block := part.getAnthropicBlock()

		if e.currentAgentMessage != nil {
			e.currentAgentMessage.Content = append(e.currentAgentMessage.Content, block)
		} else {
			e.messages = append(e.messages, anthropic.NewAssistantMessage(block))
			e.currentAgentMessage = &e.messages[len(e.messages)-1]
		}
		e.currentUserMessage = nil
	default:
		e.err = fmt.Errorf("unsupported model response part type: %T", p)
	}
}

func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	parts := make([]anthropic.ToolResultBlockParamContentUnion, 0, len(output))
	for _, value := range output {
		ref, ok := value.(serializable.VReference)
		if !ok || ref.Type() != resource.ReferenceType {
			text, err := model.ToolOutputValueText(value)
			if err != nil {
				e.err = err
				return
			}
			parts = append(parts, anthropic.ToolResultBlockParamContentUnion{
				OfText: &anthropic.TextBlockParam{
					Text: fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text),
				},
			})
			continue
		}
		instruction, err := e.resources.RenderInstruction(ref.ID(), model.ResourceLocationToolResult)
		if text := model.ToolOutputResourceText(callID, instruction, err); text != "" {
			parts = append(parts, anthropic.ToolResultBlockParamContentUnion{OfText: &anthropic.TextBlockParam{Text: text}})
		}
		if err == nil && instruction.Content != nil && !resource.IsText(instruction.Summary.MediaType) {
			parts = append(parts, toolResultContentBlock(instruction.Summary.MediaType, instruction.Content))
		}
	}

	content := anthropic.ContentBlockParamUnion{
		OfToolResult: &anthropic.ToolResultBlockParam{
			ToolUseID: callID,
			Content:   parts,
			IsError:   param.NewOpt(isError),
		},
	}

	if e.currentUserMessage != nil {
		e.currentUserMessage.Content = append(e.currentUserMessage.Content, content)
	} else {
		e.messages = append(e.messages, anthropic.NewUserMessage(
			content,
		))
		e.currentUserMessage = &e.messages[len(e.messages)-1]
	}
	e.currentAgentMessage = nil
}

// The SDK has no type for these blocks yet.
type toolAdditionBlock struct {
	Type string         `json:"type"`
	Tool toolDefinition `json:"tool"`
}

type toolDefinition struct {
	Type       string          `json:"type"`
	Definition json.RawMessage `json:"definition"`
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

func (e *partEncoder) CreateRequest(ctx context.Context) (anthropic.MessageNewParams, error) {
	if e.err != nil {
		return anthropic.MessageNewParams{}, e.err
	}

	var system []anthropic.TextBlockParam
	for _, part := range e.identityParts {
		system = append(system, anthropic.TextBlockParam{Text: part})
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
		system = append(system, anthropic.TextBlockParam{Text: sb.String()})
	}

	if len(e.taskInstructionsParts) > 0 {
		var sb strings.Builder
		sb.WriteString("<task_instructions>\n")
		for _, part := range e.taskInstructionsParts {
			sb.WriteString(part)
			sb.WriteString("\n\n")
		}
		sb.WriteString("</task_instructions>\n")
		system = append(system, anthropic.TextBlockParam{Text: sb.String()})
	}

	// Two cache breakpoints, both with the default 5 minute TTL. One ends the
	// tools and system prompt, which change least, so they are read from the
	// cache whatever happens later in the messages. The one at the top level
	// is set on the last block, and moves forward as the history grows.
	if len(system) > 0 {
		system[len(system)-1].CacheControl = anthropic.NewCacheControlEphemeralParam()
	} else if len(e.toolDefs) > 0 && e.toolDefs[len(e.toolDefs)-1].OfTool != nil {
		last := *e.toolDefs[len(e.toolDefs)-1].OfTool
		last.CacheControl = anthropic.NewCacheControlEphemeralParam()
		e.toolDefs[len(e.toolDefs)-1] = anthropic.ToolUnionParam{OfTool: &last}
	}

	return anthropic.MessageNewParams{
		System:       system,
		Messages:     e.messages,
		Tools:        e.toolDefs,
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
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
	js, err := serializable.AppendRawJSON(nil, v)
	e.value = string(js)
	e.err = err
}

// Anthropic takes images up to 5 MB and PDFs up to 32 MB.
const (
	maxImageBytes = 5 << 20
	maxPDFBytes   = 32 << 20
)

// resourceContentRenderMode is how Anthropic renders content, in a message and
// in a tool result alike: images, PDFs and text, up to their size limits.
func resourceContentRenderMode(summary resource.Summary, _ model.ResourceLocation) model.ResourceContentRenderMode {
	mediaType := summary.MediaType
	var maxBytes int64
	switch {
	case isImage(mediaType):
		maxBytes = maxImageBytes
	case isPDF(mediaType):
		maxBytes = maxPDFBytes
	}
	return model.DecideResourceContentRenderMode(summary, isImage(mediaType) || isPDF(mediaType) || resource.IsText(mediaType), maxBytes)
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

// messageContentBlock is media content as the block a message holds it in.
func messageContentBlock(mediaType string, data []byte) anthropic.ContentBlockParamUnion {
	switch {
	case isImage(mediaType):
		return anthropic.ContentBlockParamUnion{OfImage: imageBlock(mediaType, data)}
	case isPDF(mediaType):
		return anthropic.ContentBlockParamUnion{OfDocument: documentBlock(data)}
	}
	return anthropic.NewTextBlock(model.CannotShowContent(mediaType))
}

// toolResultContentBlock is media content as the block a tool result holds it
// in.
func toolResultContentBlock(mediaType string, data []byte) anthropic.ToolResultBlockParamContentUnion {
	switch {
	case isImage(mediaType):
		return anthropic.ToolResultBlockParamContentUnion{OfImage: imageBlock(mediaType, data)}
	case isPDF(mediaType):
		return anthropic.ToolResultBlockParamContentUnion{OfDocument: documentBlock(data)}
	}
	return anthropic.ToolResultBlockParamContentUnion{OfText: &anthropic.TextBlockParam{Text: model.CannotShowContent(mediaType)}}
}

func imageBlock(mediaType string, data []byte) *anthropic.ImageBlockParam {
	return &anthropic.ImageBlockParam{Source: anthropic.ImageBlockParamSourceUnion{OfBase64: &anthropic.Base64ImageSourceParam{
		Data:      base64.StdEncoding.EncodeToString(data),
		MediaType: anthropic.Base64ImageSourceMediaType(normalized(mediaType)),
	}}}
}

func documentBlock(data []byte) *anthropic.DocumentBlockParam {
	return &anthropic.DocumentBlockParam{Source: anthropic.DocumentBlockParamSourceUnion{OfBase64: &anthropic.Base64PDFSourceParam{
		Data: base64.StdEncoding.EncodeToString(data),
	}}}
}
