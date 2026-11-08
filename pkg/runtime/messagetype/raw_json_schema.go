package messagetype

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/partite-ai/mesh/pkg/jsonschemacheck"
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
	var keywords map[string]json.RawMessage
	if err := json.Unmarshal(schema, &keywords); err != nil {
		return nil, fmt.Errorf("the schema is not a JSON object: %w", err)
	}
	resolved, err := resolveJSONSchema(schema)
	if err != nil {
		return nil, err
	}
	return &rawJSONSchemaMessageType{keywords: keywords, resolved: resolved}, nil
}

type rawJSONSchemaMessageType struct {
	keywords map[string]json.RawMessage
	resolved *jsonschema.Resolved
}

func (r *rawJSONSchemaMessageType) Validate(value serializable.VMap) error {
	var e jsonModelEncoder
	value.Encode(&e)
	if e.err != nil {
		return fmt.Errorf("failed to encode value: %w", e.err)
	}
	if err := r.resolved.Validate(e.val); err != nil {
		return fmt.Errorf("value does not match schema: %w", err)
	}
	return nil
}

// resolveJSONSchema reads a schema and prepares it for validation. The
// validator knows draft-07 and draft 2020-12. A schema that names another
// draft, such as 2019-09, is validated as 2020-12, which keeps the keywords
// most of them share.
func resolveJSONSchema(raw []byte) (*jsonschema.Resolved, error) {
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, fmt.Errorf("failed to read schema: %w", err)
	}
	if err := jsonschemacheck.CheckSafeToValidate(raw); err != nil {
		return nil, err
	}
	switch schema.Schema {
	case "", draft07, draft07Secure, draft202012:
	default:
		schema.Schema = ""
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to compile schema: %w", err)
	}
	return resolved, nil
}

// The $schema values the validator knows.
const (
	draft07       = "http://json-schema.org/draft-07/schema#"
	draft07Secure = "https://json-schema.org/draft-07/schema#"
	draft202012   = "https://json-schema.org/draft/2020-12/schema"
)

// EncodeJSONSchema returns a new map each time, so a caller that adds to it,
// such as one that gives the schema a description, changes nothing here.
func (r *rawJSONSchemaMessageType) EncodeJSONSchema() map[string]any {
	out := make(map[string]any, len(r.keywords))
	for keyword, value := range r.keywords {
		out[keyword] = value
	}
	return out
}
