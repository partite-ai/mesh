package messagetype

import (
	"encoding/json"
	"strings"
	"sync"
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

// Validating against a schema that refers to itself without reading deeper
// into the value would overflow the stack, which ends the process. It is refused
// instead.
func TestAValueIsNotCheckedAgainstASchemaThatLoops(t *testing.T) {
	mt, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"allOf":[{"$ref":"#"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := mt.Validate(serializable.NewMap()); err == nil || !strings.Contains(err.Error(), "could not be checked") {
		t.Errorf("got %v, want the value refused as not checkable", err)
	}
}

// Each level of this schema applies the next twice, so checking a value takes
// time exponential in how deep it is. A value 40 levels deep would take days;
// checking stops instead.
func TestAValueThatTakesTooLongToCheckIsRefused(t *testing.T) {
	mt, err := MessageTypeFromRawJSONSchema(json.RawMessage(`{"$defs":{"X":{"type":"object","properties":{"a":{"allOf":[{"$ref":"#/$defs/X"},{"$ref":"#/$defs/X"}]}}}},"$ref":"#/$defs/X"}`))
	if err != nil {
		t.Fatal(err)
	}
	value := serializable.NewMap()
	for range 40 {
		value = serializable.NewMap(serializable.ObjectProperty{Key: "a", Value: value})
	}
	if err := mt.Validate(value); err == nil || !strings.Contains(err.Error(), "could not be checked") {
		t.Errorf("got %v, want the value refused as too long to check", err)
	}
}

func TestRawSchemaCacheIsConcurrencySafeAndIsolated(t *testing.T) {
	raw := json.RawMessage(`{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}},"required":["zeta"]}`)
	const workers = 16
	const iters = 50

	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for range iters {
				mt, err := MessageTypeFromRawJSONSchema(raw)
				if err != nil {
					t.Errorf("MessageTypeFromRawJSONSchema: %v", err)
					return
				}
				m := mt.EncodeJSONSchema()
				m["extra"] = w
				if _, ok := mt.EncodeJSONSchema()["extra"]; ok {
					t.Error("EncodeJSONSchema leaked mutation to subsequent caller")
					return
				}
				if err := mt.Validate(serializable.NewMap(serializable.ObjectProperty{Key: "zeta", Value: serializable.VString("ok")})); err != nil {
					t.Errorf("valid input refused: %v", err)
					return
				}
				if err := mt.Validate(serializable.NewMap(serializable.ObjectProperty{Key: "zeta", Value: serializable.VInt(1)})); err == nil {
					t.Error("invalid input accepted")
					return
				}
			}
		})
	}
	wg.Wait()
}
