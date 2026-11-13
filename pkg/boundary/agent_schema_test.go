package boundary

import (
	"encoding/json"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
)

// Taking arguments out of a schema keeps the others as they were, a "$ref"
// and its siblings included.
func TestWithoutArgumentsKeepsTheOtherProperties(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{"type":"object","properties":{"spec":{"$ref":"#/$defs/Spec","description":"The spec."},"currency":{"type":"string"}},"required":["spec","currency"],"$defs":{"Spec":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	narrowed, err := withoutArguments(schema, []string{"currency"})
	if err != nil {
		t.Fatal(err)
	}
	offered, err := json.Marshal(narrowed.EncodeJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"$defs":{"Spec":{"type":"string"}},"properties":{"spec":{"$ref":"#/$defs/Spec","description":"The spec."}},"required":["spec"],"type":"object"}`; string(offered) != want {
		t.Errorf("offered as %s\nwant %s", offered, want)
	}
}
