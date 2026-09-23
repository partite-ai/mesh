package google

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type partEncoder struct {
	toolDefs                   []*genai.FunctionDeclaration
	identityParts              []string
	taskInstructionsParts      []string
	systemInstructionsParts    []systemInstructionsPart
	artifacts                  []*model.Artifact
	currentInputMessage        *genai.Content
	currentOutputMessage       *genai.Content
	messages                   []*genai.Content
	callIDToToolName           map[string]string
	pendingArtifactResolutions []pendingArtifactResolution
	err                        error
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

	var responseContents []*genai.Part

	if de.value != "" {
		responseContents = append(responseContents, genai.NewPartFromText(de.value))
	}

	if e.currentInputMessage != nil {
		e.currentInputMessage.Parts = append(e.currentInputMessage.Parts, responseContents...)
	} else {
		var message genai.Content
		message.Parts = append(message.Parts, responseContents...)
		message.Role = "user"
		e.messages = append(e.messages, &message)
		e.currentInputMessage = &message
	}

	for _, ref := range refsEncoder.refs {
		e.pendingArtifactResolutions = append(e.pendingArtifactResolutions, pendingArtifactResolution{
			artifactURI: ref,
			attachTo:    e.currentInputMessage,
		})
	}

	e.currentOutputMessage = nil
}

func (e *partEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	var googlePart *genai.Part
	switch part := part.(type) {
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

func (e *partEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	var outItem serializable.Value
	if len(output) == 1 {
		outItem = output[0]
	} else {
		outItem = serializable.NewList(output...)
	}

	data, err := serializable.ToDeserializedJSON(outItem)
	if err != nil {
		e.err = fmt.Errorf("failed to encode tool call output: %w", err)
		return
	}

	var part genai.FunctionResponse
	part.ID = callID
	part.Name = e.callIDToToolName[callID]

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
		e.currentInputMessage.Parts = append(e.currentInputMessage.Parts, &genai.Part{
			FunctionResponse: &part,
		})
	} else {
		var message genai.Content
		message.Parts = append(message.Parts, &genai.Part{
			FunctionResponse: &part,
		})
		message.Role = "user"
		e.messages = append(e.messages, &message)
		e.currentInputMessage = &message
	}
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
		system = append(system, genai.NewPartFromText(sb.String()))
	}

	for _, res := range e.pendingArtifactResolutions {
		for _, part := range e.artifacts {
			if part.URI == res.artifactURI && part.ReadContent != nil {
				content, err := part.ReadContent(ctx)
				if err != nil {
					return nil, nil, err
				}
				res.attachTo.Parts = append(res.attachTo.Parts, &genai.Part{
					InlineData: &genai.Blob{
						MIMEType: part.MimeType,
						Data:     content,
					},
				})
				break
			}
		}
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
	attachTo    *genai.Content
}
