package openaicompatible

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/openai/openai-go/shared"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []openai.ChatCompletionToolParam
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	artifacts               []*model.Artifact
	currentInputMessage     *openai.ChatCompletionUserMessageParam
	currentOutputMessage    *openai.ChatCompletionAssistantMessageParam
	// pendingReasoning is the reasoning of the answer being replayed. It
	// goes on the next assistant message, which the text or tool call part
	// of the same answer creates.
	pendingReasoning           map[string]any
	messages                   []openai.ChatCompletionMessageParamUnion
	pendingArtifactResolutions []pendingArtifactResolution
	err                        error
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

func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.pendingReasoning = nil

	var refsEncoder extractArtifactRefsEncoder
	data.Encode(&refsEncoder)

	if refsEncoder.err != nil {
		e.err = refsEncoder.err
		return
	}

	var de dataEncoder
	data.Encode(&de)

	if de.err != nil {
		e.err = de.err
	}

	var responseContents []openai.ChatCompletionContentPartUnionParam

	if de.value != "" {
		responseContents = append(responseContents, openai.ChatCompletionContentPartUnionParam{
			OfText: &openai.ChatCompletionContentPartTextParam{
				Text: de.value,
			},
		})
	}

	if e.currentInputMessage == nil {
		e.currentInputMessage = &openai.ChatCompletionUserMessageParam{
			Role: "user",
		}
	}

	var message openai.ChatCompletionUserMessageParam
	message.Content.OfArrayOfContentParts = append(message.Content.OfArrayOfContentParts, responseContents...)
	message.Role = "user"
	e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
		OfUser: &message,
	})
	e.currentInputMessage = &message

	for _, ref := range refsEncoder.refs {
		e.pendingArtifactResolutions = append(e.pendingArtifactResolutions, pendingArtifactResolution{
			artifactURI: ref,
			attachTo:    e.currentInputMessage,
		})
	}

	e.currentOutputMessage = nil
}

func (e *partEncoder) applyPendingReasoning(msg *openai.ChatCompletionAssistantMessageParam) {
	if e.pendingReasoning == nil {
		return
	}
	msg.SetExtraFields(e.pendingReasoning)
	e.pendingReasoning = nil
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	switch part := part.(type) {
	case modelResponseThinking:
		e.pendingReasoning = map[string]any{part.field: part.text}
	case modelResponsePart:
		param := part.getOpenAIPart().ToAssistantMessageParam()
		e.applyPendingReasoning(&param)
		e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
			OfAssistant: &param,
		})
		e.currentOutputMessage = nil
		e.currentInputMessage = nil
	case *modelResponseToolCall:
		if e.currentOutputMessage == nil {
			e.currentOutputMessage = &openai.ChatCompletionAssistantMessageParam{
				Role: "assistant",
			}
			e.applyPendingReasoning(e.currentOutputMessage)
		}
		e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
			OfAssistant: e.currentOutputMessage,
		})

		argsText, err := serializable.AppendJSON(nil, part.input)
		if err != nil {
			e.err = err
			return
		}
		e.currentOutputMessage.ToolCalls = append(e.currentOutputMessage.ToolCalls, openai.ChatCompletionMessageToolCallParam{
			ID: part.GetToolCallID(),
			Function: openai.ChatCompletionMessageToolCallFunctionParam{
				Name:      part.GetToolName(),
				Arguments: string(argsText),
			},
		})
		e.currentInputMessage = nil
	default:
		e.err = fmt.Errorf("unsupported model response part type: %T", part)
	}
}

func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.pendingReasoning = nil

	if isError {
		errorMessages := make([]string, len(output))
		for i, v := range output {
			var de dataEncoder
			v.Encode(&de)
			if de.err != nil {
				e.err = de.err
				return
			}

			errorMessages[i] = de.value
		}

		errorMessage := "ERROR: " + strings.Join(errorMessages, ", ")

		e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
			OfTool: &openai.ChatCompletionToolMessageParam{
				ToolCallID: callID,
				Content: openai.ChatCompletionToolMessageParamContentUnion{
					OfString: param.NewOpt(errorMessage),
				},
			},
		})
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
		e.err = de.err
		return
	}

	message := fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, de.value)
	e.messages = append(e.messages, openai.ChatCompletionMessageParamUnion{
		OfTool: &openai.ChatCompletionToolMessageParam{
			ToolCallID: callID,
			Content: openai.ChatCompletionToolMessageParamContentUnion{
				OfString: param.NewOpt(message),
			},
		},
	})

	e.currentInputMessage = nil
	e.currentOutputMessage = nil
}

func (e *partEncoder) EncodeArtifact(art *model.Artifact) {
	e.artifacts = append(e.artifacts, art)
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

	if len(e.artifacts) > 0 {
		var sb strings.Builder
		sb.WriteString("<artifacts>\n")
		for _, part := range e.artifacts {
			sb.WriteString("\t<artifact>\n")
			sb.WriteString("\t\t<artifact_uri>")
			sb.WriteString(part.URI)
			sb.WriteString("</artifact_uri>\n")
			sb.WriteString("\t\t<mime_type>")
			sb.WriteString(part.MimeType)
			sb.WriteString("</mime_type>\n")
			if part.PromptInstructions != "" {
				sb.WriteString("\t\t<instructions>")
				sb.WriteString(part.PromptInstructions)
				sb.WriteString("</instructions>\n")
			}
			var de dataEncoder
			part.Metadata.Encode(&de)
			if de.err != nil {
				e.err = de.err
			}
			sb.WriteString("\t\t<metadata>")
			sb.WriteString(de.value)
			sb.WriteString("</metadata>\n")
			sb.WriteString("\t\t<valid_operations>")
			sb.WriteString(strings.Join(part.OperationNames, ","))
			sb.WriteString("</valid_operations>\n")
			sb.WriteString("\t</artifact>\n")
		}
		sb.WriteString("</artifacts>\n")
		system = append(system, openai.ChatCompletionMessageParamUnion{
			OfDeveloper: &openai.ChatCompletionDeveloperMessageParam{
				Content: openai.ChatCompletionDeveloperMessageParamContentUnion{
					OfString: param.NewOpt(sb.String()),
				},
			},
		})
	}

	for _, res := range e.pendingArtifactResolutions {
		for _, part := range e.artifacts {
			if part.URI == res.artifactURI && part.ReadContent != nil {
				content, err := part.ReadContent(ctx)
				if err != nil {
					return nil, err
				}
				switch part.MimeType {
				case "image/jpeg", "image/png", "image/gif", "image/webp":
					//data:[<media-type>][;base64],<data>
					url := fmt.Sprintf("data:%s;base64,", part.MimeType)
					url += base64.StdEncoding.EncodeToString(content)

					res.attachTo.Content.OfArrayOfContentParts = append(res.attachTo.Content.OfArrayOfContentParts, openai.ChatCompletionContentPartUnionParam{
						OfImageURL: &openai.ChatCompletionContentPartImageParam{
							ImageURL: openai.ChatCompletionContentPartImageImageURLParam{
								URL: url,
							},
						},
					})
				case "application/pdf":
					var fileName param.Opt[string]
					if fn, ok := serializable.GetMapValue[string](part.Metadata, "filename"); ok {
						fileName = param.NewOpt(fn)
					}
					res.attachTo.Content.OfArrayOfContentParts = append(res.attachTo.Content.OfArrayOfContentParts, openai.ChatCompletionContentPartUnionParam{
						OfFile: &openai.ChatCompletionContentPartFileParam{
							File: openai.ChatCompletionContentPartFileFileParam{
								FileData: param.NewOpt(base64.StdEncoding.EncodeToString(content)),
								Filename: fileName,
							},
						},
					})
				default:
					if part.MimeType == "application/json" || strings.HasPrefix(part.MimeType, "text/") {
						var inputText responses.ResponseInputTextParam
						inputText.Text = string(content)
						res.attachTo.Content.OfArrayOfContentParts = append(res.attachTo.Content.OfArrayOfContentParts, openai.ChatCompletionContentPartUnionParam{
							OfText: &openai.ChatCompletionContentPartTextParam{
								Text: inputText.Text,
							},
						})
					} else {
						return nil, fmt.Errorf("unsupported mime type for exposing to model: %s", part.MimeType)
					}
				}
				break
			}
		}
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

type extractArtifactRefsEncoder struct {
	refs []string
	err  error
}

func (e *extractArtifactRefsEncoder) String(v string) {
}
func (e *extractArtifactRefsEncoder) Bool(v bool) {
}
func (e *extractArtifactRefsEncoder) Int(v int) {
}
func (e *extractArtifactRefsEncoder) Float(v float64) {
}
func (e *extractArtifactRefsEncoder) List(v serializable.VList) {
	for _, item := range v.Items(&e.err) {
		if e.err != nil {
			return
		}
		if item != nil {
			item.Encode(e)
		}
	}
}
func (e *extractArtifactRefsEncoder) Map(v serializable.VMap) {
	for _, v := range v.Items() {
		if e.err != nil {
			return
		}
		if v != nil {
			v.Encode(e)
		}
	}
}

func (e *extractArtifactRefsEncoder) Reference(v serializable.VReference) {
	e.refs = append(e.refs, "artifact://"+v.ID())
}

type pendingArtifactResolution struct {
	artifactURI string
	attachTo    *openai.ChatCompletionUserMessageParam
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

func (e *tokenCountEncoder) EncodeArtifact(art *model.Artifact) {
	// Do nothing we only want to count chat parts, not system message
}

func (e *tokenCountEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	// Do nothing we only want to count chat parts, not system message
}
