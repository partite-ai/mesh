package messagetype

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// MessageTypeFromRawJSONSchema returns a message type for a JSON schema kept as
// it was written, such as the input schema of a tool from an MCP server.
//
// Read into a Go map, a schema loses the order of its keys, and the order of
// its properties is part of what a model reads. This type keeps the bytes.
// EncodeJSONSchema hands out the schema's top-level keywords with their values
// as written, so every nested key, such as each property, keeps its place.
func MessageTypeFromRawJSONSchema(schema json.RawMessage) (MessageType, error) {
	decoded, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("failed to read schema: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("schema.json", decoded); err != nil {
		return nil, fmt.Errorf("failed to add schema: %w", err)
	}
	compiled, err := compiler.Compile("schema.json")
	if err != nil {
		return nil, fmt.Errorf("failed to compile schema: %w", err)
	}

	var keywords map[string]json.RawMessage
	if err := json.Unmarshal(schema, &keywords); err != nil {
		return nil, fmt.Errorf("the schema is not a JSON object: %w", err)
	}
	return &rawJSONSchemaMessageType{keywords: keywords, compiled: compiled}, nil
}

type rawJSONSchemaMessageType struct {
	keywords map[string]json.RawMessage
	compiled *jsonschema.Schema
}

func (r *rawJSONSchemaMessageType) Validate(value serializable.VMap) error {
	var e jsonModelEncoder
	value.Encode(&e)
	if e.err != nil {
		return fmt.Errorf("failed to encode value: %w", e.err)
	}
	if err := r.compiled.Validate(e.val); err != nil {
		return fmt.Errorf("value does not match schema: %w", err)
	}
	return nil
}

// EncodeJSONSchema returns a new map each time, so a caller that adds to it,
// such as one that gives the schema a description, changes nothing here.
func (r *rawJSONSchemaMessageType) EncodeJSONSchema() map[string]any {
	out := make(map[string]any, len(r.keywords))
	for keyword, value := range r.keywords {
		out[keyword] = value
	}
	return out
}
