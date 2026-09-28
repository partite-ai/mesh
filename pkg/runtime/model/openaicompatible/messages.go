package openaicompatible

import (
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type modelResponsePart interface {
	getOpenAIPart() openai.ChatCompletionMessage
}

type modelResponseText struct {
	part openai.ChatCompletionMessage
}

func (m modelResponseText) GetText() string {
	return m.part.Content
}

func (m modelResponseText) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

func (m modelResponseText) getOpenAIPart() openai.ChatCompletionMessage {
	return m.part
}

func (m *modelResponseText) setOpenAIPart(part openai.ChatCompletionMessage) {
	m.part = part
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
	var zero *modelResponseToolCall
	switch seri := seri.(type) {
	case serializable.VMap:
		id, ok := serializable.GetMapValue[string](seri, "id")
		if !ok {
			return zero, fmt.Errorf("failed to get id")
		}
		name, ok := serializable.GetMapValue[string](seri, "name")
		if !ok {
			return zero, fmt.Errorf("failed to get name")
		}
		input, ok := serializable.GetMapValue[serializable.VMap](seri, "input")
		if !ok {
			return zero, fmt.Errorf("failed to get input")
		}
		return &modelResponseToolCall{
			id:    id,
			name:  name,
			input: input,
		}, nil
	}
	return zero, fmt.Errorf("expected VMap, got %T", seri)
}

type modelResponseOtherBlock struct {
	part openai.ChatCompletionMessage
}

func (m modelResponseOtherBlock) getOpenAIPart() openai.ChatCompletionMessage {
	return m.part
}

func (m *modelResponseOtherBlock) setOpenAIPart(part openai.ChatCompletionMessage) {
	m.part = part
}

func (m modelResponseOtherBlock) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type openaiPartSerde[T modelResponsePart, PT interface {
	*T
	setOpenAIPart(part openai.ChatCompletionMessage)
}] struct{}

func (m openaiPartSerde[T, PT]) Encode(part T) (serializable.Value, error) {
	raw, err := json.Marshal(part.getOpenAIPart())
	if err != nil {
		return nil, fmt.Errorf("failed to marshal block: %w", err)
	}
	return serializable.VString(raw), nil
}

func (m openaiPartSerde[T, PT]) Decode(seri serializable.Value) (T, error) {
	var zero T
	switch seri := seri.(type) {
	case serializable.VString:
		var result T
		var part openai.ChatCompletionMessage
		if err := json.Unmarshal([]byte(seri), &part); err != nil {
			return zero, fmt.Errorf("failed to unmarshal part: %w", err)
		}
		PT(&result).setOpenAIPart(part)
		return result, nil
	}
	return zero, fmt.Errorf("expected VString, got %T", seri)
}

// modelResponseThinking is the reasoning a compatible service returned
// beside its answer. field is the JSON member the service used: Fireworks
// writes reasoning_content and Cerebras writes reasoning. Both vendors want
// the reasoning back under the same member on later turns.
type modelResponseThinking struct {
	field string
	text  string
}

func (m modelResponseThinking) GetThoughts() string { return m.text }

func (m modelResponseThinking) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type modelResponseThinkingSerde struct{}

func (modelResponseThinkingSerde) Encode(part modelResponseThinking) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "field", Value: serializable.VString(part.field)},
		serializable.ObjectProperty{Key: "text", Value: serializable.VString(part.text)},
	), nil
}

func (modelResponseThinkingSerde) Decode(seri serializable.Value) (modelResponseThinking, error) {
	var zero modelResponseThinking
	field, ok := serializable.GetMapValue[string](seri, "field")
	if !ok {
		return zero, fmt.Errorf("failed to get field")
	}
	text, ok := serializable.GetMapValue[string](seri, "text")
	if !ok {
		return zero, fmt.Errorf("failed to get text")
	}
	return modelResponseThinking{field: field, text: text}, nil
}

func init() {
	serde.RegisterSerde(openaiPartSerde[modelResponseText, *modelResponseText]{})
	serde.RegisterSerde(modelResponseToolCallSerde{})
	serde.RegisterSerde(openaiPartSerde[modelResponseOtherBlock, *modelResponseOtherBlock]{})
	serde.RegisterSerde(modelResponseThinkingSerde{})
}
