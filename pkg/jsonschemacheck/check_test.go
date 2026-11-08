package jsonschemacheck

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func TestASchemaThatAppliesToTheSameValueAgainIsRefused(t *testing.T) {
	for name, schema := range map[string]string{
		"ref to the root":   `{"$ref":"#"}`,
		"allOf to the root": `{"allOf":[{"$ref":"#"}]}`,
		"two defs":          `{"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}},"$ref":"#/$defs/a"}`,
		"not":               `{"$defs":{"a":{"not":{"$ref":"#/$defs/a"}}},"$ref":"#/$defs/a"}`,
		"then":              `{"if":true,"then":{"$ref":"#"}}`,
		"dependentSchemas":  `{"dependentSchemas":{"a":{"$ref":"#"}}}`,
		"anchor":            `{"$defs":{"a":{"$anchor":"x","anyOf":[{"$ref":"#x"}]}},"$ref":"#x"}`,
		"embedded $id":      `{"$defs":{"a":{"$id":"https://example.com/a","oneOf":[{"$ref":"#"}]}},"$ref":"https://example.com/a"}`,
		"draft-07":          `{"$schema":"http://json-schema.org/draft-07/schema#","definitions":{"a":{"allOf":[{"$ref":"#/definitions/a"}]}},"allOf":[{"$ref":"#/definitions/a"}]}`,
		"draft-07 id":       `{"$schema":"http://json-schema.org/draft-07/schema#","definitions":{"a":{"$id":"#x","allOf":[{"$ref":"#x"}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckSafeToValidate([]byte(schema)); err == nil {
				t.Fatal("the schema was accepted")
			}
		})
	}
}

// Each step through properties or items reads a smaller part of the value,
// so the recursion ends with the value.
func TestASchemaThatRecursesIntoTheValueIsAccepted(t *testing.T) {
	for name, schema := range map[string]string{
		"properties": `{"type":"object","properties":{"child":{"$ref":"#"}}}`,
		"items":      `{"type":"array","items":{"$ref":"#"}}`,
		"tree": `{"$defs":{"node":{"type":"object","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}}}},
			"$ref":"#/$defs/node"}`,
		"allOf of defs": `{"$defs":{"named":{"properties":{"name":{"type":"string"}}}},"allOf":[{"$ref":"#/$defs/named"},{"required":["name"]}]}`,
		"escaped pointer": `{"$defs":{"a/b":{"type":"string"},"c~d":{"type":"number"}},
			"properties":{"x":{"$ref":"#/$defs/a~1b"},"y":{"$ref":"#/$defs/c~0d"}}}`,
		"draft-07 items array": `{"$schema":"http://json-schema.org/draft-07/schema#","items":[{"type":"string"},{"$ref":"#"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckSafeToValidate([]byte(schema)); err != nil {
				t.Fatal(err)
			}
			validate(t, schema, map[string]any{"child": map[string]any{}, "name": "n"})
		})
	}
}

// validate runs jsonschema-go over an accepted schema, which must return.
func validate(t *testing.T, raw string, value any) {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	r, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Validate(value)
}

// Each def names the next one twice, so 2^n schemas apply to the value.
func TestASchemaThatAppliesTooManySchemasToOneValueIsRefused(t *testing.T) {
	defs := map[string]any{"d20": map[string]any{"type": "string"}}
	for i := range 20 {
		next := map[string]any{"$ref": fmt.Sprintf("#/$defs/d%d", i+1)}
		defs[fmt.Sprintf("d%d", i)] = map[string]any{"allOf": []any{next, next}}
	}
	raw, err := json.Marshal(map[string]any{"$defs": defs, "$ref": "#/$defs/d0"})
	if err != nil {
		t.Fatal(err)
	}
	err = CheckSafeToValidate(raw)
	if err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("got %v, want too many schemas", err)
	}
}

func TestARefOutsideTheSchemaIsRefused(t *testing.T) {
	for name, schema := range map[string]string{
		"remote":       `{"$ref":"https://example.com/schema.json"}`,
		"missing def":  `{"$ref":"#/$defs/nope"}`,
		"no anchor":    `{"$ref":"#nope"}`,
		"not a schema": `{"enum":[{"a":1}],"$ref":"#/enum/0"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckSafeToValidate([]byte(schema)); err == nil {
				t.Fatal("the schema was accepted")
			}
		})
	}
}
