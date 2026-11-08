package messagetype

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// The schema reaches a model with its nested keys in the order they were
// written, and each caller gets a map of its own to change.
func TestARawSchemaKeepsItsOrder(t *testing.T) {
	const properties = `{"zeta":{"type":"string"},"alpha":{"type":"number"}}`
	mt, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"type":"object","properties":` + properties + `,"required":["zeta"]}`))
	if err != nil {
		t.Fatal(err)
	}

	first := mt.EncodeJSONSchema()
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"properties":`+properties) {
		t.Errorf("the schema was written as %s; want its properties in order", encoded)
	}
	first["description"] = "added by a caller"
	if _, ok := mt.EncodeJSONSchema()["description"]; ok {
		t.Error("a change to one caller's map reached the next caller")
	}
}

func TestARawSchemaValidates(t *testing.T) {
	mt, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"type":"object","properties":{"zeta":{"type":"string"}},"required":["zeta"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := mt.Validate(serializable.NewMap(serializable.ObjectProperty{Key: "zeta", Value: serializable.VString("z")})); err != nil {
		t.Errorf("a valid value was refused: %v", err)
	}
	if err := mt.Validate(serializable.NewMap()); err == nil {
		t.Error("a value missing a required property was accepted")
	}
	if _, err := MessageTypeFromRawJSONSchema(json.RawMessage(`[]`)); err == nil {
		t.Error("a schema that is not an object was accepted")
	}
}

// The validator knows draft-07 and 2020-12. A schema that names another
// draft is validated as 2020-12 rather than refused at every call.
func TestASchemaOfAnotherDraftValidates(t *testing.T) {
	for _, draft := range []string{
		"https://json-schema.org/draft/2019-09/schema",
		"http://json-schema.org/draft-07/schema#",
	} {
		mt, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"$schema":"` + draft + `","type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`))
		if err != nil {
			t.Fatalf("%s: %v", draft, err)
		}
		if err := mt.Validate(serializable.NewMap(serializable.ObjectProperty{Key: "n", Value: serializable.VInt(3)})); err != nil {
			t.Errorf("%s: a valid value was refused: %v", draft, err)
		}
		if err := mt.Validate(serializable.NewMap(serializable.ObjectProperty{Key: "n", Value: serializable.VString("x")})); err == nil {
			t.Errorf("%s: a string passed as an integer", draft)
		}
	}
}

func TestASchemaFromAMapValidates(t *testing.T) {
	mt, err := MessageTypeFromJSONSchema(map[string]any{
		"type":       "object",
		"properties": map[string]any{"zeta": map[string]any{"type": "string"}},
		"required":   []any{"zeta"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mt.Validate(serializable.NewMap()); err == nil {
		t.Error("a value missing a required property was accepted")
	}
	if _, err := MessageTypeFromJSONSchema(map[string]any{"type": 5}); err == nil {
		t.Error("an invalid schema was accepted")
	}
}

// Validating against a schema that refers to itself without going into the
// value would overflow the stack.
func TestASchemaThatLoopsIsRefused(t *testing.T) {
	if _, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"allOf":[{"$ref":"#"}]}`)); err == nil {
		t.Error("a schema that loops was accepted")
	}
}
