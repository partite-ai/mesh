package google

import (
	"encoding/json"
	"fmt"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type modelResponsePart interface {
	getGooglePart() *genai.Part
}

type modelResponseText struct {
	part *genai.Part
}

func (m modelResponseText) GetText() string {
	return m.part.Text
}

func (m modelResponseText) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

func (m modelResponseText) getGooglePart() *genai.Part {
	return m.part
}

func (m *modelResponseText) setGooglePart(part *genai.Part) {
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

func (m *modelResponseToolCall) getGooglePart() *genai.Part {
	args, _ := serializable.ToDeserializedJSON(m.input)
	return &genai.Part{
		FunctionCall: &genai.FunctionCall{
			ID:   m.id,
			Name: m.name,
			Args: args.(map[string]any),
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
			id:    string(id),
			name:  string(name),
			input: input,
		}, nil
	default:
		return zero, fmt.Errorf("expected VMap, got %T", seri)
	}
}

type modelResponseThinking struct {
	part *genai.Part
}

func (m modelResponseThinking) GetThoughts() string {
	return m.part.Text
}

func (m modelResponseThinking) getGooglePart() *genai.Part {
	return m.part
}

func (m *modelResponseThinking) setGooglePart(part *genai.Part) {
	m.part = part
}

func (m modelResponseThinking) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type modelResponseOtherBlock struct {
	part *genai.Part
}

func (m modelResponseOtherBlock) getGooglePart() *genai.Part {
	return m.part
}

func (m *modelResponseOtherBlock) setGooglePart(part *genai.Part) {
	m.part = part
}

func (m modelResponseOtherBlock) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(m)
}

type googlePartSerde[T modelResponsePart, PT interface {
	*T
	setGooglePart(part *genai.Part)
}] struct{}

func (m googlePartSerde[T, PT]) Encode(part T) (serializable.Value, error) {
	raw, err := json.Marshal(part.getGooglePart())
	if err != nil {
		return nil, fmt.Errorf("failed to marshal block: %w", err)
	}
	return serializable.VString(raw), nil
}

func (m googlePartSerde[T, PT]) Decode(seri serializable.Value) (T, error) {
	var zero T
	switch seri := seri.(type) {
	case serializable.VString:
		var result T
		var part genai.Part
		if err := json.Unmarshal([]byte(seri), &part); err != nil {
			return zero, fmt.Errorf("failed to unmarshal part: %w", err)
		}
		PT(&result).setGooglePart(&part)
		return result, nil
	}
	return zero, fmt.Errorf("expected VString, got %T", seri)
}

func init() {
	serde.RegisterSerde(googlePartSerde[modelResponseText, *modelResponseText]{})
	serde.RegisterSerde(modelResponseToolCallSerde{})
	serde.RegisterSerde(googlePartSerde[modelResponseThinking, *modelResponseThinking]{})
	serde.RegisterSerde(googlePartSerde[modelResponseOtherBlock, *modelResponseOtherBlock]{})
}
