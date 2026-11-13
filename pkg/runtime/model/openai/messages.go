package openai

import (
	"encoding/json"
	"fmt"
	"strings"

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

// GetText joins the message's content parts. A refusal is shown as its text.
func (m modelResponseText) GetText() string {
	var text strings.Builder
	for _, content := range m.part.Content {
		if content.Text != "" {
			text.WriteString(content.Text)
		} else {
			text.WriteString(content.Refusal)
		}
	}
	return text.String()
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

	// item is the function call as the API returned it, with its item ID and
	// status. It is replayed as it is. A call stored before items were kept
	// has none, and is rebuilt from the fields above.
	item *responses.ResponseOutputItemUnion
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
	if m.item != nil {
		return *m.item
	}
	args, _ := serializable.AppendRawJSON(nil, m.input)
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
	properties := []serializable.ObjectProperty{
		{
			Key:   "id",
			Value: serializable.VString(part.id),
		},
		{
			Key:   "name",
			Value: serializable.VString(part.name),
		},
		{
			Key:   "input",
			Value: part.input,
		},
	}
	if part.item != nil {
		properties = append(properties, serializable.ObjectProperty{
			Key:   "item",
			Value: serializable.VString(part.item.RawJSON()),
		})
	}
	return serializable.NewMap(properties...), nil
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

		var item *responses.ResponseOutputItemUnion
		if raw, ok := serializable.GetMapValue[string](seri, "item"); ok {
			item = new(responses.ResponseOutputItemUnion)
			if err := json.Unmarshal([]byte(raw), item); err != nil {
				return zero, fmt.Errorf("read 'item' of tool call part: %w", err)
			}
		}

		return &modelResponseToolCall{
			id:    id,
			name:  name,
			input: input,
			item:  item,
		}, nil
	default:
		return zero, fmt.Errorf("expected VMap, got %T", seri)
	}
}

type modelResponseThinking struct {
	part responses.ResponseOutputItemUnion
}

// GetThoughts joins the reasoning summaries. A request that asks for none gets
// a reasoning item with an empty summary.
func (m modelResponseThinking) GetThoughts() string {
	summaries := m.part.AsReasoning().Summary
	texts := make([]string, 0, len(summaries))
	for _, summary := range summaries {
		texts = append(texts, summary.Text)
	}
	return strings.Join(texts, "\n\n")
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
