package model

import (
	"encoding/json"
	"fmt"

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
	EncodeResources(resources *Resources)
	EncodeUserPromptPart(data serializable.Value)
	EncodeMemoryPart(description string, records []MemoryRecord)
	EncodeConversationHistoryPart(turns []ConversationTurn)
	EncodeToolOutput(callID string, output []serializable.Value, isError bool)
	EncodeModelResponsePart(part ModelResponsePart)
}

type NullMessagePartEncoder struct{}

func (NullMessagePartEncoder) EncodeToolDefinition(name string, description string, schema ToolSchema) {
}
func (NullMessagePartEncoder) EncodeIdentityPart(id string)                                 {}
func (NullMessagePartEncoder) EncodeTaskInstructionsPart(text string)                       {}
func (NullMessagePartEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {}
func (NullMessagePartEncoder) EncodeResources(resources *Resources)                         {}
func (NullMessagePartEncoder) EncodeUserPromptPart(data serializable.Value)                 {}
func (NullMessagePartEncoder) EncodeMemoryPart(string, []MemoryRecord)                      {}
func (NullMessagePartEncoder) EncodeConversationHistoryPart([]ConversationTurn)             {}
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

// ModelResponsePartStructured is an answer in the shape that
// Request.OutputSchema asked for.
type ModelResponsePartStructured interface {
	ModelResponsePart
	GetStructuredOutput() serializable.Value
}

// NewStructuredOutputPart returns the answer of a request that named an output
// schema. Every provider returns the same part for such an answer, because the
// value is already in the common form by the time it is read.
func NewStructuredOutputPart(value serializable.Value) ModelResponsePartStructured {
	return structuredOutputPart{value}
}

type structuredOutputPart struct {
	value serializable.Value
}

func (s structuredOutputPart) GetStructuredOutput() serializable.Value {
	return s.value
}

func (s structuredOutputPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeModelResponsePart(s)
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

// JSONSchemaMap returns the JSON schema of a tool schema as plain Go values:
// maps, slices, strings, numbers and booleans.
//
// EncodeJSONSchema returns values that marshal correctly and that a caller
// cannot read, which suits a field that a provider hands straight to its
// service. A provider that must read the schema, such as one that takes the
// property names on a field of their own, reads it through this.
func JSONSchemaMap(schema ToolSchema) (map[string]any, error) {
	if schema == nil {
		return map[string]any{"type": "object"}, nil
	}
	encoded, err := json.Marshal(schema.EncodeJSONSchema())
	if err != nil {
		return nil, fmt.Errorf("failed to encode JSON schema: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, fmt.Errorf("failed to read JSON schema: %w", err)
	}
	return out, nil
}

// A ToolDefinitionPart offers the model a tool. Before the history, it is part
// of the tool list. In the history, it is a tool that became available at that
// point: an encoder whose model takes tools mid-conversation adds it there,
// and any other adds it to the tool list.
type ToolDefinitionPart struct {
	Name        string
	Description string
	Schema      ToolSchema
}

func NewToolDefinitionPart(name string, description string, schema ToolSchema) ToolDefinitionPart {
	return ToolDefinitionPart{Name: name, Description: description, Schema: schema}
}

func (p ToolDefinitionPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeToolDefinition(p.Name, p.Description, p.Schema)
}
