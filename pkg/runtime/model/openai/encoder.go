package openai

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []responses.ToolUnionParam
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	resources               *model.Resources
	currentInputMessage     *responses.ResponseInputItemMessageParam
	messages                []responses.ResponseInputItemUnionParam

	// cacheBreakpoints says the model takes explicit cache breakpoints. The
	// caller sets it before encoding.
	cacheBreakpoints bool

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

	e.toolDefs = append(e.toolDefs, responses.ToolUnionParam{
		OfFunction: &responses.FunctionToolParam{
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
// refers to follows it, as its element, with media content as an item after
// it.
func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
	var de dataEncoder
	data.Encode(&de)
	if de.err != nil {
		e.err = de.err
		return
	}

	var contents responses.ResponseInputMessageContentListParam
	if de.value != "" {
		contents = append(contents, responses.ResponseInputContentParamOfInputText(de.value))
	}
	for _, handle := range model.ResourceHandles(data) {
		instruction, err := e.resources.RenderInstruction(handle, model.ResourceLocationInput)
		if text := model.ResourceElement(instruction, err); text != "" {
			contents = append(contents, responses.ResponseInputContentParamOfInputText(text))
		}
		if err == nil && instruction.Content != nil && !resource.IsText(instruction.Summary.MediaType) {
			contents = append(contents, inputContent(&instruction))
		}
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Content = append(e.currentInputMessage.Content, contents...)
	} else {
		var message responses.ResponseInputItemMessageParam
		message.Content = contents
		message.Role = "user"
		e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
			OfInputMessage: &message,
		})
		e.currentInputMessage = &message
	}
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	// What the model said ends the user message before it. A user prompt after
	// it starts a new one, so the history only grows at the end.
	e.currentInputMessage = nil

	switch part := part.(type) {
	case modelResponsePart:
		switch variant := part.getOpenAIPart().AsAny().(type) {
		case responses.ResponseOutputMessage:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfOutputMessage: &param,
			})
		case responses.ResponseFileSearchToolCall:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfFileSearchCall: &param,
			})
		case responses.ResponseFunctionToolCall:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfFunctionCall: &param,
			})
		case responses.ResponseFunctionWebSearch:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfWebSearchCall: &param,
			})
		case responses.ResponseComputerToolCall:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfComputerCall: &param,
			})
		case responses.ResponseReasoningItem:
			// A request stores no response, so a reasoning item stored without
			// its encrypted content refers to nothing and is left out.
			if variant.EncryptedContent == "" {
				return
			}
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfReasoning: &param,
			})
		case responses.ResponseCodeInterpreterToolCall:
			param := variant.ToParam()
			e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
				OfCodeInterpreterCall: &param,
			})
		}
	default:
		e.err = fmt.Errorf("unknown model response part type: %T", part)
		return
	}
}

// EncodeToolOutput writes a tool's output. An output that holds only text is
// one string. One with an image or a PDF the model can take is a list of
// content items, with the text in input_text items.
func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.currentInputMessage = nil

	// The output is a list of content items when it shows an image or a PDF,
	// and one string otherwise.
	var contents []map[string]any
	var texts []string
	shown := false
	for _, value := range output {
		ref, ok := value.(serializable.VReference)
		if !ok || ref.Type() != resource.ReferenceType {
			text, err := model.ToolOutputValueText(value)
			if err != nil {
				e.err = err
				return
			}
			texts = append(texts, text)
			contents = append(contents, map[string]any{"type": "input_text", "text": fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text)})
			continue
		}
		instruction, err := e.resources.RenderInstruction(ref.ID(), model.ResourceLocationToolResult)
		if text := model.ResourceElement(instruction, err); text != "" {
			texts = append(texts, text)
			contents = append(contents, map[string]any{"type": "input_text", "text": text})
		}
		if err != nil || instruction.Content == nil || resource.IsText(instruction.Summary.MediaType) {
			continue
		}
		mediaType, data := instruction.Summary.MediaType, instruction.Content
		switch {
		case isImage(mediaType):
			contents = append(contents, map[string]any{"type": "input_image", "image_url": dataURL(mediaType, data)})
			shown = true
		case isPDF(mediaType):
			contents = append(contents, map[string]any{"type": "input_file", "file_data": dataURL(mediaType, data), "filename": cmp.Or(instruction.Summary.Name, instruction.HandleID+".pdf")})
			shown = true
		default:
			texts = append(texts, model.CannotShowContent(mediaType))
			contents = append(contents, map[string]any{"type": "input_text", "text": model.CannotShowContent(mediaType)})
		}
	}
	if !shown {
		text := strings.Join(texts, "\n")
		e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
			OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
				CallID: callID,
				Output: toolOutputMessage(callID, text, isError),
			},
		})
		return
	}

	// openai-go v1.12.0 types the output as a string, so the item is written
	// as the API takes it.
	if isError {
		contents = append([]map[string]any{{"type": "input_text", "text": "ERROR:"}}, contents...)
	}
	raw, err := json.Marshal(map[string]any{
		"type":    "function_call_output",
		"call_id": callID,
		"output":  contents,
	})
	if err != nil {
		e.err = err
		return
	}
	e.messages = append(e.messages, param.Override[responses.ResponseInputItemUnionParam](json.RawMessage(raw)))
}

func toolOutputMessage(callID, text string, isError bool) string {
	if isError {
		return "ERROR: " + text
	}
	return fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text)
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

func (e *partEncoder) CreateRequest(ctx context.Context) (responses.ResponseNewParamsInputUnion, error) {
	if e.err != nil {
		return responses.ResponseNewParamsInputUnion{}, e.err
	}

	var system []responses.ResponseInputItemUnionParam
	for _, part := range e.identityParts {
		system = append(system, responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Role: "developer",
				Content: responses.EasyInputMessageContentUnionParam{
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
		system = append(system, responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Role: "developer",
				Content: responses.EasyInputMessageContentUnionParam{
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
		system = append(system, responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Role: "developer",
				Content: responses.EasyInputMessageContentUnionParam{
					OfString: param.NewOpt(sb.String()),
				},
			},
		})
	}

	// The model places a cache breakpoint at the latest message itself. One
	// more ends the developer instructions, which requests with different
	// conversations share, so they are read from the cache whatever follows.
	if e.cacheBreakpoints && len(system) > 0 {
		last := system[len(system)-1].OfMessage
		text := responses.ResponseInputTextParam{Text: last.Content.OfString.Value}
		text.SetExtraFields(map[string]any{
			"prompt_cache_breakpoint": map[string]any{"mode": "explicit"},
		})
		system[len(system)-1] = responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Role: last.Role,
				Content: responses.EasyInputMessageContentUnionParam{
					OfInputItemContentList: responses.ResponseInputMessageContentListParam{
						{OfInputText: &text},
					},
				},
			},
		}
	}

	return responses.ResponseNewParamsInputUnion{
		OfInputItemList: responses.ResponseInputParam(append(system, e.messages...)),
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

// OpenAI takes images up to 20 MB and files up to 32 MB.
const (
	maxImageBytes = 20 << 20
	maxFileBytes  = 32 << 20
)

// resourceContentRenderMode is how OpenAI renders content, in a message and in
// a tool result alike: images, PDFs and text, up to their size limits.
func resourceContentRenderMode(summary resource.Summary, _ model.ResourceLocation) model.ResourceContentRenderMode {
	mediaType := summary.MediaType
	var maxBytes int64
	switch {
	case isImage(mediaType):
		maxBytes = maxImageBytes
	case isPDF(mediaType):
		maxBytes = maxFileBytes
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

// inputContent is a resource's media content as the block a message holds it
// in.
func inputContent(instruction *model.ResourceRenderInstruction) responses.ResponseInputContentUnionParam {
	mediaType, data := instruction.Summary.MediaType, instruction.Content
	switch {
	case isImage(mediaType):
		var image responses.ResponseInputImageParam
		image.ImageURL = param.NewOpt(dataURL(mediaType, data))
		return responses.ResponseInputContentUnionParam{OfInputImage: &image}
	case isPDF(mediaType):
		var file responses.ResponseInputFileParam
		file.FileData = param.NewOpt(dataURL(mediaType, data))
		// A PDF is sent under its name, or its handle.
		file.Filename = param.NewOpt(cmp.Or(instruction.Summary.Name, instruction.HandleID+".pdf"))
		return responses.ResponseInputContentUnionParam{OfInputFile: &file}
	}
	return responses.ResponseInputContentParamOfInputText(model.CannotShowContent(mediaType))
}

func dataURL(mediaType string, data []byte) string {
	return "data:" + normalized(mediaType) + ";base64," + base64.StdEncoding.EncodeToString(data)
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
	case modelResponsePart:
		switch variant := part.getOpenAIPart().AsAny().(type) {
		case responses.ResponseOutputMessage:
			for _, content := range variant.Content {
				responseText += content.Text
			}
		case responses.ResponseFileSearchToolCall:
			responseText += variant.RawJSON()
		case responses.ResponseFunctionToolCall:
			responseText += variant.RawJSON()
		case responses.ResponseFunctionWebSearch:
			responseText += variant.RawJSON()
		case responses.ResponseComputerToolCall:
			responseText += variant.RawJSON()
		case responses.ResponseReasoningItem:
			responseText += variant.RawJSON()
		case responses.ResponseCodeInterpreterToolCall:
			responseText += variant.RawJSON()
		}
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

// promptCacheKey names the prefix requests share: the tools and the developer
// instructions. Before GPT-5.6, requests with one key go to the machines that
// hold its cache, so requests that share the prefix share the cache.
func (e *partEncoder) promptCacheKey() (string, error) {
	prefix, err := json.Marshal(struct {
		Tools              []responses.ToolUnionParam
		Identity           []string
		SystemInstructions []systemInstructionsPart
		TaskInstructions   []string
	}{e.toolDefs, e.identityParts, e.systemInstructionsParts, e.taskInstructionsParts})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(prefix)
	return "mesh-prefix:" + hex.EncodeToString(sum[:16]), nil
}
