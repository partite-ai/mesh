package messagetype

import (
	"encoding/json"
	"errors"
	"fmt"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/partite-ai/jsonschema-go/jsonschema"
	"golang.org/x/sync/singleflight"

	"github.com/partite-ai/mesh/pkg/serializable"
)

const (
	// rawSchemaCacheSize bounds how many compiled JSON schemas stay in memory.
	// Agent steps and checkpoint restores repeatedly compile the same MCP tool
	// input schemas, and rawJSONSchemaMessageType is immutable once resolved.
	rawSchemaCacheSize = 4096
	// maxCachedSchemaBytes avoids retaining unusually large schemas in the
	// process-wide cache.
	maxCachedSchemaBytes = 1 << 20
)

var (
	rawSchemaCache, _ = lru.New[string, *rawJSONSchemaMessageType](rawSchemaCacheSize)
	rawSchemaGroup    singleflight.Group
)

// MessageTypeFromRawJSONSchema returns a message type for a JSON schema kept as
// it was written, such as the input schema of a tool from an MCP server.
//
// Read into a Go map, a schema loses the order of its keys, and the order of
// its properties is part of what a model reads. This type keeps the bytes.
// EncodeJSONSchema hands out the schema's top-level keywords with their values
// as written, so every nested key, such as each property, keeps its place.
func MessageTypeFromRawJSONSchema(schema json.RawMessage) (MessageType, error) {
	if len(schema) <= maxCachedSchemaBytes {
		key := string(schema)
		if cached, ok := rawSchemaCache.Get(key); ok {
			return cached, nil
		}
		res, err, _ := rawSchemaGroup.Do(key, func() (any, error) {
			if cached, ok := rawSchemaCache.Get(key); ok {
				return cached, nil
			}
			compiled, err := compileRawJSONSchema(schema)
			if err != nil {
				return nil, err
			}
			rawSchemaCache.Add(key, compiled)
			return compiled, nil
		})
		if err != nil {
			return nil, err
		}
		return res.(*rawJSONSchemaMessageType), nil
	}
	return compileRawJSONSchema(schema)
}

func compileRawJSONSchema(schema json.RawMessage) (*rawJSONSchemaMessageType, error) {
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
	return validateAgainst(r.resolved, e.val)
}

// Bounds on validating a value against a schema, which may come from anyone
// who configures a mesh or serves it tools.
const (
	// MaxValidationSteps bounds how many schemas one validation applies. Some
	// schemas take time exponential in how deep the value is, such as one
	// whose properties lead back to it twice through allOf. A million steps
	// take about 0.15 s.
	MaxValidationSteps = 1_000_000
	// MaxValidationDepth bounds how deeply validation recurses. A schema that
	// leads back to itself for the same value, such as {"$ref": "#"}, would
	// otherwise recurse until the stack overflowed, which ends the process.
	// Each level takes about 1.3 KB of stack, so this is 2 MB at most, and
	// room for values nested a few hundred levels deep.
	MaxValidationDepth = 1000
)

// CheckedAgainstSchema reports whether a validation error says something about
// the value, and not that the value could not be checked within
// MaxValidationSteps and MaxValidationDepth.
func CheckedAgainstSchema(err error) bool {
	return !errors.Is(err, jsonschema.ErrValidationStepLimit) && !errors.Is(err, jsonschema.ErrValidationDepthLimit)
}

// validateAgainst validates value against schema, within MaxValidationSteps
// and MaxValidationDepth.
func validateAgainst(schema *jsonschema.Resolved, value any) error {
	err := schema.ValidateWith(value, &jsonschema.ValidateOptions{MaxSteps: MaxValidationSteps, MaxDepth: MaxValidationDepth})
	switch {
	case err != nil && !CheckedAgainstSchema(err):
		return fmt.Errorf("the value could not be checked against the schema: %w", err)
	case err != nil:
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
