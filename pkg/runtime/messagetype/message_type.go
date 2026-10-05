package messagetype

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func MessageTypeFromSerializableType(t serializable.Type) MessageType {
	return toolMessageTypeSerializableTypeAdapter{
		t: t,
	}
}

type toolMessageTypeSerializableTypeAdapter struct {
	t serializable.Type
}

func (a toolMessageTypeSerializableTypeAdapter) Validate(args serializable.VMap) error {
	_, err := a.t.Validate(args)
	if err != nil {
		return fmt.Errorf("invalid value for schema: %w", err)
	}
	return nil
}

func (a toolMessageTypeSerializableTypeAdapter) EncodeJSONSchema() map[string]any {
	st := serializable.JsonSchemaFromType(a.t, serializable.JsonSchemaSerializerOptionIncludeGroundingInstructions)
	m := make(map[string]any)
	for k, v := range st.AsVMap().Items() {
		m[k] = serializable.JsonMarshaller{Value: v}
	}
	return m
}

func (a toolMessageTypeSerializableTypeAdapter) ToSerializableType() serializable.Type {
	return a.t
}

func MessageTypeFromJSONSchema(rawSchema map[string]any) (MessageType, error) {
	encoded, err := json.Marshal(rawSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to encode schema: %w", err)
	}
	resolved, err := resolveJSONSchema(encoded)
	if err != nil {
		return nil, err
	}
	return &jsonSchemaMessageType{
		raw:      rawSchema,
		resolved: resolved,
	}, nil
}

type jsonSchemaMessageType struct {
	raw      map[string]any
	resolved *jsonschema.Resolved
}

func (j *jsonSchemaMessageType) Validate(value serializable.VMap) error {
	var e jsonModelEncoder
	value.Encode(&e)
	if e.err != nil {
		return fmt.Errorf("failed to encode value: %w", e.err)
	}
	if err := j.resolved.Validate(e.val); err != nil {
		return fmt.Errorf("value does not match schema: %w", err)
	}
	return nil
}

func (j *jsonSchemaMessageType) EncodeJSONSchema() map[string]any {
	return j.raw
}

type jsonModelEncoder struct {
	val any
	err error
}

func (e *jsonModelEncoder) String(s string) {
	e.val = s
}

func (e *jsonModelEncoder) Int(i int) {
	e.val = i
}

func (e *jsonModelEncoder) Float(f float64) {
	e.val = f
}

func (e *jsonModelEncoder) Bool(b bool) {
	e.val = b
}

func (e *jsonModelEncoder) List(l serializable.VList) {
	content := make([]any, l.LengthHint())
	for i, item := range l.Items(&e.err) {
		if e.err != nil {
			return
		}

		if item == nil {
			content[i] = nil
			continue
		}
		var c jsonModelEncoder
		item.Encode(&c)
		if c.err != nil {
			e.err = c.err
			return
		}
		content[i] = c.val
	}
	e.val = content
}

func (e *jsonModelEncoder) Map(m serializable.VMap) {
	content := make(map[string]any)
	for i, item := range m.Items() {
		if item == nil {
			content[i] = nil
			continue
		}
		var c jsonModelEncoder
		item.Encode(&c)
		if c.err != nil {
			e.err = c.err
			return
		}
		content[i] = c.val
	}
	e.val = content
}

func (e *jsonModelEncoder) Reference(ref serializable.VReference) {
	e.val = ref.ID()
}
