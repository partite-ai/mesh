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
