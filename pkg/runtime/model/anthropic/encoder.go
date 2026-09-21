package anthropic

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                []anthropic.ToolUnionParam
	identityParts           []string
	taskInstructionsParts   []string
	systemInstructionsParts []systemInstructionsPart
	artifacts               []*model.Artifact
	referencedArtifacts     []string
	messages                []anthropic.MessageParam
	currentAgentMessage     *anthropic.MessageParam
	currentUserMessage      *anthropic.MessageParam
	err                     error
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

	e.toolDefs = append(e.toolDefs, anthropic.ToolUnionParam{
		OfTool: &anthropic.ToolParam{
			Name:        name,
			Description: param.NewOpt(description),
			InputSchema: anthropic.ToolInputSchemaParam{
				ExtraFields: jsonSchema,
			},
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

	e.referencedArtifacts = append(e.referencedArtifacts, refsEncoder.refs...)

	if e.currentUserMessage != nil {
		e.currentUserMessage.Content = append(e.currentUserMessage.Content, anthropic.NewTextBlock(de.value))
	} else {
		e.messages = append(e.messages, anthropic.NewUserMessage(
			anthropic.NewTextBlock(de.value),
		))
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
	parts := make([]anthropic.ToolResultBlockParamContentUnion, len(output))
	for i, v := range output {
		var de dataEncoder
		v.Encode(&de)
		if de.err != nil {
			e.err = de.err
			return
		}
		parts[i] = anthropic.ToolResultBlockParamContentUnion{
			OfText: &anthropic.TextBlockParam{
				Text: fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, de.value),
			},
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

func (e *partEncoder) EncodeArtifact(art *model.Artifact) {
	e.artifacts = append(e.artifacts, art)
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
		system = append(system, anthropic.TextBlockParam{Text: sb.String()})
	}

	var artifactParts []anthropic.ContentBlockParamUnion
	includedArtifacts := make(map[string]bool)
	for _, ref := range e.referencedArtifacts {
		if includedArtifacts[ref] {
			continue
		}
		includedArtifacts[ref] = true
		for _, part := range e.artifacts {
			if part.URI == ref && part.ReadContent != nil {
				content, err := part.ReadContent(ctx)
				if err != nil {
					return anthropic.MessageNewParams{}, err
				}
				artifactParts = append(artifactParts, anthropic.NewTextBlock(
					fmt.Sprintf("<artifact_content artifact_uri=%q>", part.URI),
				))
				switch part.MimeType {
				case "image/jpeg", "image/png", "image/gif", "image/webp":
					artifactParts = append(artifactParts, anthropic.NewImageBlockBase64(
						part.MimeType,
						base64.StdEncoding.EncodeToString(content),
					))
				case "application/pdf":
					artifactParts = append(artifactParts, anthropic.NewDocumentBlock(anthropic.Base64PDFSourceParam{
						Data: base64.StdEncoding.EncodeToString(content),
					}))
				default:
					if part.MimeType == "application/json" || strings.HasPrefix(part.MimeType, "text/") {
						artifactParts = append(artifactParts, anthropic.NewTextBlock(
							string(content),
						))
					} else {
						return anthropic.MessageNewParams{}, fmt.Errorf("unsupported mime type for exposing to model: %s", part.MimeType)
					}
				}
				artifactParts = append(artifactParts, anthropic.NewTextBlock(
					"</artifact_content>",
				))
				break
			}
		}
	}

	e.messages[0].Content = append(artifactParts, e.messages[0].Content...)

	return anthropic.MessageNewParams{
		System:   system,
		Messages: e.messages,
		Tools:    e.toolDefs,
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
	js, err := serializable.AppendJSON(nil, v)
	e.value = string(js)
	e.err = err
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
