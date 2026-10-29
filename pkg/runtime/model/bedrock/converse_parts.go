package bedrock

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// converseText is a text block of a Converse answer.
type converseText struct {
	text string
}

func (p converseText) GetText() string { return p.text }

func (p converseText) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

// converseToolUse is a tool use block of a Converse answer.
type converseToolUse struct {
	id    string
	name  string
	input serializable.VMap
}

func (p converseToolUse) GetToolCallID() string       { return p.id }
func (p converseToolUse) GetToolName() string         { return p.name }
func (p converseToolUse) GetInput() serializable.VMap { return p.input }

func (p converseToolUse) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

// converseReasoning is a reasoning block of a Converse answer.
type converseReasoning struct {
	text      string
	signature string
	wireID    string
}

func (p converseReasoning) GetThoughts() string { return p.text }

func (p converseReasoning) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

type converseTextSerde struct{}

func (converseTextSerde) Encode(p converseText) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "text", Value: serializable.VString(p.text)},
	), nil
}

func (converseTextSerde) Decode(v serializable.Value) (converseText, error) {
	text, ok := serializable.GetMapValue[string](v, "text")
	if !ok {
		return converseText{}, fmt.Errorf("failed to get text")
	}
	return converseText{text: text}, nil
}

type converseToolUseSerde struct{}

func (converseToolUseSerde) Encode(p converseToolUse) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "id", Value: serializable.VString(p.id)},
		serializable.ObjectProperty{Key: "name", Value: serializable.VString(p.name)},
		serializable.ObjectProperty{Key: "input", Value: p.input},
	), nil
}

func (converseToolUseSerde) Decode(v serializable.Value) (converseToolUse, error) {
	id, ok := serializable.GetMapValue[string](v, "id")
	if !ok {
		return converseToolUse{}, fmt.Errorf("failed to get id")
	}
	name, ok := serializable.GetMapValue[string](v, "name")
	if !ok {
		return converseToolUse{}, fmt.Errorf("failed to get name")
	}
	input, ok := serializable.GetMapValue[serializable.VMap](v, "input")
	if !ok {
		return converseToolUse{}, fmt.Errorf("failed to get input")
	}
	return converseToolUse{id: id, name: name, input: input}, nil
}

type converseReasoningSerde struct{}

func (converseReasoningSerde) Encode(p converseReasoning) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "text", Value: serializable.VString(p.text)},
		serializable.ObjectProperty{Key: "signature", Value: serializable.VString(p.signature)},
		serializable.ObjectProperty{Key: "wireID", Value: serializable.VString(p.wireID)},
	), nil
}

func (converseReasoningSerde) Decode(v serializable.Value) (converseReasoning, error) {
	text, ok := serializable.GetMapValue[string](v, "text")
	if !ok {
		return converseReasoning{}, fmt.Errorf("failed to get text")
	}
	signature, ok := serializable.GetMapValue[string](v, "signature")
	if !ok {
		return converseReasoning{}, fmt.Errorf("failed to get signature")
	}
	wireID, ok := serializable.GetMapValue[string](v, "wireID")
	if !ok {
		return converseReasoning{}, fmt.Errorf("failed to get wireID")
	}
	return converseReasoning{text: text, signature: signature, wireID: wireID}, nil
}

func init() {
	serde.RegisterSerde(converseTextSerde{})
	serde.RegisterSerde(converseToolUseSerde{})
	serde.RegisterSerde(converseReasoningSerde{})
}
