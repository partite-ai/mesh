package anthropic

import (
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type modelResponsePart interface {
	getAnthropicBlock() anthropic.ContentBlockParamUnion
}

type modelResponseText struct {
	block anthropic.ContentBlockParamUnion
}

func (m modelResponseText) GetText() string {
	return *m.block.GetText()
}

func (m modelResponseText) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

func (m modelResponseText) getAnthropicBlock() anthropic.ContentBlockParamUnion {
	return m.block
}

func (m *modelResponseText) setAnthropicBlock(block anthropic.ContentBlockParamUnion) {
	m.block = block
}

type modelResponseToolCall struct {
	id    string
	name  string
	input serializable.VMap
}

func (m *modelResponseToolCall) GetToolCallID() string {
	return m.id
}

func (m *modelResponseToolCall) GetToolName() string {
	return m.name
}

func (m *modelResponseToolCall) GetInput() serializable.VMap {
	return m.input
}

func (m *modelResponseToolCall) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

func (m *modelResponseToolCall) getAnthropicBlock() anthropic.ContentBlockParamUnion {
	return anthropic.ContentBlockParamUnion{
		OfToolUse: &anthropic.ToolUseBlockParam{
			ID:    m.id,
			Name:  m.name,
			Input: serializableJsonWrapper{m.input},
		},
	}
}

type modelResponseToolCallSerde struct{}

func (m modelResponseToolCallSerde) Encode(part *modelResponseToolCall) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "id",
			Value: serializable.VString(part.id),
		},
		serializable.ObjectProperty{
			Key:   "name",
			Value: serializable.VString(part.name),
		},
		serializable.ObjectProperty{
			Key:   "input",
			Value: part.input,
		},
	), nil
}

func (m modelResponseToolCallSerde) Decode(seri serializable.Value) (*modelResponseToolCall, error) {
	switch seri := seri.(type) {
	case serializable.VMap:
		id, ok := serializable.GetMapValue[string](seri, "id")
		if !ok {
			return nil, fmt.Errorf("missing 'id' field in tool call part")
		}
		name, ok := serializable.GetMapValue[string](seri, "name")
		if !ok {
			return nil, fmt.Errorf("missing 'name' field in tool call part")
		}
		input, ok := serializable.GetMapValue[serializable.VMap](seri, "input")
		if !ok {
			return nil, fmt.Errorf("missing 'input' field in tool call part")
		}

		return &modelResponseToolCall{
			id:    id,
			name:  name,
			input: input,
		}, nil
	}
	return nil, fmt.Errorf("expected VMap, got %T", seri)
}

type modelResponseThinking struct {
	block anthropic.ContentBlockParamUnion
}

func (m modelResponseThinking) GetThoughts() string {
	return *m.block.GetThinking()
}

func (m modelResponseThinking) getAnthropicBlock() anthropic.ContentBlockParamUnion {
	return m.block
}

func (m *modelResponseThinking) setAnthropicBlock(block anthropic.ContentBlockParamUnion) {
	m.block = block
}

func (m modelResponseThinking) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

// modelResponseProgressUpdate is a progress update the model wrote between
// tool calls. It comes back as a thinking block but is written for the user,
// so it reads as text. It is sent back to the model as the thinking block it was.
type modelResponseProgressUpdate struct {
	block anthropic.ContentBlockParamUnion
}

func (m modelResponseProgressUpdate) GetText() string {
	return *m.block.GetThinking()
}

func (m modelResponseProgressUpdate) getAnthropicBlock() anthropic.ContentBlockParamUnion {
	return m.block
}

func (m *modelResponseProgressUpdate) setAnthropicBlock(block anthropic.ContentBlockParamUnion) {
	m.block = block
}

func (m modelResponseProgressUpdate) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type modelResponseOtherBlock struct {
	union anthropic.ContentBlockParamUnion
}

func (m modelResponseOtherBlock) getAnthropicBlock() anthropic.ContentBlockParamUnion {
	return m.union
}

func (m *modelResponseOtherBlock) setAnthropicBlock(block anthropic.ContentBlockParamUnion) {
	m.union = block
}

func (m modelResponseOtherBlock) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type anthropicBlockSerde[T modelResponsePart, PT interface {
	*T
	setAnthropicBlock(block anthropic.ContentBlockParamUnion)
}] struct{}

func (m anthropicBlockSerde[T, PT]) Encode(part T) (serializable.Value, error) {
	raw, err := json.Marshal(part.getAnthropicBlock())
	if err != nil {
		return nil, fmt.Errorf("failed to marshal block: %w", err)
	}
	return serializable.VString(raw), nil
}

func (m anthropicBlockSerde[T, PT]) Decode(seri serializable.Value) (T, error) {
	var zero T
	switch seri := seri.(type) {
	case serializable.VString:
		var result T
		var block anthropic.ContentBlockParamUnion
		if err := json.Unmarshal([]byte(seri), &block); err != nil {
			return zero, fmt.Errorf("failed to unmarshal block: %w", err)
		}
		PT(&result).setAnthropicBlock(block)
		return result, nil
	}
	return zero, fmt.Errorf("expected VString, got %T", seri)
}

func init() {
	serde.RegisterSerde(anthropicBlockSerde[modelResponseText, *modelResponseText]{})
	serde.RegisterSerde(modelResponseToolCallSerde{})
	serde.RegisterSerde(anthropicBlockSerde[modelResponseThinking, *modelResponseThinking]{})
	serde.RegisterSerde(anthropicBlockSerde[modelResponseProgressUpdate, *modelResponseProgressUpdate]{})
	serde.RegisterSerde(anthropicBlockSerde[modelResponseOtherBlock, *modelResponseOtherBlock]{})
}

type serializableJsonWrapper struct {
	serializable.Value
}

func (s serializableJsonWrapper) MarshalJSON() ([]byte, error) {
	if s.Value == nil {
		return []byte("null"), nil
	}
	data, err := serializable.AppendRawJSON(nil, s.Value)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal serializable value: %w", err)
	}
	return data, nil
}
