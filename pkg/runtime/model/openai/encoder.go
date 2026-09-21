package openai

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/tiktoken-go/tokenizer"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                   []responses.ToolUnionParam
	identityParts              []string
	taskInstructionsParts      []string
	systemInstructionsParts    []systemInstructionsPart
	artifacts                  []*model.Artifact
	currentInputMessage        *responses.ResponseInputItemMessageParam
	messages                   []responses.ResponseInputItemUnionParam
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

func (e *partEncoder) EncodeUserPromptPart(data serializable.Value) {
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

	var responseContents responses.ResponseInputMessageContentListParam

	if de.value != "" {
		responseContents = append(responseContents, responses.ResponseInputContentParamOfInputText(de.value))
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Content = append(e.currentInputMessage.Content, responseContents...)
	} else {
		var message responses.ResponseInputItemMessageParam
		message.Content = append(message.Content, responseContents...)
		message.Role = "user"
		e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
			OfInputMessage: &message,
		})
		e.currentInputMessage = &message
	}

	for _, ref := range refsEncoder.refs {
		e.pendingArtifactResolutions = append(e.pendingArtifactResolutions, pendingArtifactResolution{
			artifactURI: ref,
			attachTo:    e.currentInputMessage,
		})
	}
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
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

func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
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

		e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
			OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
				CallID: callID,
				Output: errorMessage,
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
	e.messages = append(e.messages, responses.ResponseInputItemUnionParam{
		OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
			CallID: callID,
			Output: message,
		},
	})

	e.currentInputMessage = nil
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
		system = append(system, responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Role: "developer",
				Content: responses.EasyInputMessageContentUnionParam{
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
					return responses.ResponseNewParamsInputUnion{}, err
				}
				switch part.MimeType {
				case "image/jpeg", "image/png", "image/gif", "image/webp":
					var inputImage responses.ResponseInputImageParam
					//data:[<media-type>][;base64],<data>
					url := fmt.Sprintf("data:%s;base64,", part.MimeType)
					url += base64.StdEncoding.EncodeToString(content)
					inputImage.ImageURL = param.NewOpt(url)

					res.attachTo.Content = append(res.attachTo.Content, responses.ResponseInputContentUnionParam{
						OfInputImage: &inputImage,
					})
				case "application/pdf":
					var inputDocument responses.ResponseInputFileParam
					inputDocument.FileData = param.NewOpt(base64.StdEncoding.EncodeToString(content))
					if filename, ok := serializable.GetMapValue[string](part.Metadata, "filename"); ok {
						inputDocument.Filename = param.NewOpt(filename)
					}
					res.attachTo.Content = append(res.attachTo.Content, responses.ResponseInputContentUnionParam{
						OfInputFile: &inputDocument,
					})
				default:
					if part.MimeType == "application/json" || strings.HasPrefix(part.MimeType, "text/") {
						var inputText responses.ResponseInputTextParam
						inputText.Text = string(content)
						res.attachTo.Content = append(res.attachTo.Content, responses.ResponseInputContentUnionParam{
							OfInputText: &inputText,
						})
					} else {
						return responses.ResponseNewParamsInputUnion{}, fmt.Errorf("unsupported mime type for exposing to model: %s", part.MimeType)
					}
				}
				break
			}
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
	attachTo    *responses.ResponseInputItemMessageParam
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

func (e *tokenCountEncoder) EncodeArtifact(art *model.Artifact) {
	// Do nothing we only want to count chat parts, not system message
}

func (e *tokenCountEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	// Do nothing we only want to count chat parts, not system message
}
