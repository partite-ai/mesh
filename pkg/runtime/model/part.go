package model

import (
	"context"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type MessagePart interface {
	EncodeMessagePart(encoder MessagePartEncoder)
}

type ToolSchema interface {
	EncodeJSONSchema() map[string]any
}

func ToolSchemaFromSerializableType(schema serializable.Type) ToolSchema {
	return serializableTypeSchemaAdapter{schema}
}

type MessagePartEncoder interface {
	EncodeToolDefinition(name string, description string, schema ToolSchema)
	EncodeIdentityPart(id string)
	EncodeTaskInstructionsPart(text string)
	EncodeSystemInstructionsPart(sectionName string, text string)
	EncodeArtifact(artifact *Artifact)
	EncodeMemorySlotPart(slotName string, value serializable.Value)
	EncodeUserPromptPart(data serializable.Value)
	EncodeToolOutput(callID string, output []serializable.Value, isError bool)
	EncodeModelResponsePart(part ModelResponsePart)
}

type NullMessagePartEncoder struct{}

func (NullMessagePartEncoder) EncodeToolDefinition(name string, description string, schema ToolSchema) {
}
func (NullMessagePartEncoder) EncodeIdentityPart(id string)                                   {}
func (NullMessagePartEncoder) EncodeTaskInstructionsPart(text string)                         {}
func (NullMessagePartEncoder) EncodeSystemInstructionsPart(sectionName string, text string)   {}
func (NullMessagePartEncoder) EncodeArtifact(artifact *Artifact)                              {}
func (NullMessagePartEncoder) EncodeMemorySlotPart(slotName string, value serializable.Value) {}
func (NullMessagePartEncoder) EncodeUserPromptPart(data serializable.Value)                   {}
func (NullMessagePartEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
}
func (NullMessagePartEncoder) EncodeModelResponsePart(part ModelResponsePart) {}

type ModelResponsePart interface {
	MessagePart
}

type ModelResponsePartText interface {
	ModelResponsePart
	GetText() string
}

type ModelResponsePartThinking interface {
	ModelResponsePart
	GetThoughts() string
}

type ModelResponsePartToolUse interface {
	ModelResponsePart
	GetToolCallID() string
	GetToolName() string
	GetInput() serializable.VMap
}

func NewUserMessagePart(data serializable.Value) MessagePart {
	return userPart{data}
}

type userPart struct {
	serializable.Value
}

func (u userPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeUserPromptPart(u.Value)
}

func NewToolOutputPart(callID string, output []serializable.Value, isError bool) MessagePart {
	return &toolOutputPart{callID, output, isError}
}

type toolOutputPart struct {
	callID  string
	output  []serializable.Value
	isError bool
}

func (t *toolOutputPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeToolOutput(t.callID, t.output, t.isError)
}

func NewIdentityPart(id string) MessagePart {
	return identityPart{id}
}

type identityPart struct {
	id string
}

func (i identityPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeIdentityPart(i.id)
}

func NewTaskInstructionsPart(text string) MessagePart {
	return taskInstructionsPart{text}
}

type taskInstructionsPart struct {
	text string
}

func (t taskInstructionsPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeTaskInstructionsPart(t.text)
}

func NewSystemInstructionsPart(sectionName string, text string) MessagePart {
	return systemInstructionsPart{sectionName, text}
}

type systemInstructionsPart struct {
	sectionName string
	text        string
}

func (s systemInstructionsPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeSystemInstructionsPart(s.sectionName, s.text)
}

type Artifact struct {
	URI                string
	MimeType           string
	PromptInstructions string
	Metadata           serializable.VMap
	OperationNames     []string
	ReadContent        func(ctx context.Context) ([]byte, error)
}

type serializableTypeSchemaAdapter struct {
	schema serializable.Type
}

func (s serializableTypeSchemaAdapter) EncodeJSONSchema() map[string]any {
	st := serializable.JsonSchemaFromType(s.schema, serializable.JsonSchemaSerializerOptionIncludeGroundingInstructions)
	m := make(map[string]any)
	for k, v := range st.AsVMap().Items() {
		m[k] = serializable.JsonMarshaller{Value: v}
	}
	return m
}
