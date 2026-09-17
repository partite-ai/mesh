package openai

import (
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go/responses"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type modelResponsePart interface {
	getOpenAIPart() responses.ResponseOutputItemUnion
}

type modelResponseText struct {
	part responses.ResponseOutputItemUnion
}

func (m modelResponseText) GetText() string {
	if m.part.Content[0].Text != "" {
		return m.part.Content[0].Text
	}
	return m.part.Content[0].Refusal
}

func (m modelResponseText) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

func (m modelResponseText) getOpenAIPart() responses.ResponseOutputItemUnion {
	return m.part
}

func (m *modelResponseText) setOpenAIPart(part responses.ResponseOutputItemUnion) {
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

func (m *modelResponseToolCall) getOpenAIPart() responses.ResponseOutputItemUnion {
	args, _ := serializable.AppendJSON(nil, m.input)
	raw, _ := json.Marshal(map[string]string{
		"type":      "function_call",
		"call_id":   m.id,
		"name":      m.name,
		"arguments": string(args),
	})
	var part responses.ResponseOutputItemUnion
	_ = part.UnmarshalJSON(raw)
	return part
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
			return zero, fmt.Errorf("missing 'id' field in tool call part")
		}
		name, ok := serializable.GetMapValue[string](seri, "name")
		if !ok {
			return zero, fmt.Errorf("missing 'name' field in tool call part")
		}
		input, ok := serializable.GetMapValue[serializable.VMap](seri, "input")
		if !ok {
			return zero, fmt.Errorf("missing 'input' field in tool call part")
		}

		return &modelResponseToolCall{
			id:    id,
			name:  name,
			input: input,
		}, nil
	default:
		return zero, fmt.Errorf("expected VMap, got %T", seri)
	}
}

type modelResponseThinking struct {
	part responses.ResponseOutputItemUnion
}

func (m modelResponseThinking) GetThoughts() string {
	return m.part.AsReasoning().Summary[0].Text
}

func (m modelResponseThinking) getOpenAIPart() responses.ResponseOutputItemUnion {
	return m.part
}

func (m *modelResponseThinking) setOpenAIPart(part responses.ResponseOutputItemUnion) {
	m.part = part
}

func (m modelResponseThinking) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type modelResponseOtherBlock struct {
	part responses.ResponseOutputItemUnion
}

func (m modelResponseOtherBlock) getOpenAIPart() responses.ResponseOutputItemUnion {
	return m.part
}

func (m *modelResponseOtherBlock) setOpenAIPart(part responses.ResponseOutputItemUnion) {
	m.part = part
}

func (m modelResponseOtherBlock) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type openaiPartSerde[T modelResponsePart, PT interface {
	*T
	setOpenAIPart(part responses.ResponseOutputItemUnion)
}] struct{}

// Encode stores the raw JSON the API returned. A json.Marshal of the union would flatten every variant's fields into the stored form,
// and ToParam replays that form to the API, which rejects the extra fields.
func (m openaiPartSerde[T, PT]) Encode(part T) (serializable.Value, error) {
	return serializable.VString(part.getOpenAIPart().RawJSON()), nil
}

func (m openaiPartSerde[T, PT]) Decode(seri serializable.Value) (T, error) {
	var zero T
	switch seri := seri.(type) {
	case serializable.VString:
		var result T
		var part responses.ResponseOutputItemUnion
		if err := json.Unmarshal([]byte(seri), &part); err != nil {
			return zero, fmt.Errorf("failed to unmarshal part: %w", err)
		}
		PT(&result).setOpenAIPart(part)
		return result, nil
	}
	return zero, fmt.Errorf("expected VString, got %T", seri)
}

func init() {
	serde.RegisterSerde(openaiPartSerde[modelResponseText, *modelResponseText]{})
	serde.RegisterSerde(modelResponseToolCallSerde{})
	serde.RegisterSerde(openaiPartSerde[modelResponseThinking, *modelResponseThinking]{})
	serde.RegisterSerde(openaiPartSerde[modelResponseOtherBlock, *modelResponseOtherBlock]{})
}
