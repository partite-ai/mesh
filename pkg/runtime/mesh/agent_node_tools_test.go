package mesh

import (
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A call to a link or response makes a reference where the type says one can
// be, so an agent can pass a resource on. A tool with a JSON Schema of its own
// gets its arguments as the model wrote them.
func TestACallMakesReferencesWhereItsTypeSaysSo(t *testing.T) {
	args, err := serializable.ReadRawJSON(strings.NewReader(`{"file":{"$ref":"resource://r1"},"note":{"$ref":"resource://r2"}}`))
	if err != nil {
		t.Fatal(err)
	}
	linkType := messagetype.MessageTypeFromSerializableType(&serializable.TMap{
		Properties: serializable.TProperties{
			{Name: "file", Type: &serializable.TReference{}},
			{Name: "note", Type: &serializable.TMap{AdditionalProperties: optional.Of(true)}},
		},
	})
	action, err := selectTool(&externaltool.Definition{Name: "pass_on", MessageType: linkType}, "c1", args.(serializable.VMap))
	if err != nil {
		t.Fatalf("selectTool: %v", err)
	}
	if file, _ := serializable.GetMapValue[serializable.VReference](action.input, "file"); file == nil || file.ID() != "r1" {
		t.Errorf("file is %#v, want the reference r1", file)
	}
	if note, _ := serializable.GetMapValue[serializable.VMap](action.input, "note"); note == nil {
		t.Errorf("note is not kept as a map: %#v", action.input)
	}

	toolType, err := messagetype.MessageTypeFromJSONSchema(map[string]any{"type": "object"})
	if err != nil {
		t.Fatal(err)
	}
	// A map's check writes what it checked into the map, so the tool gets
	// arguments read afresh.
	args, err = serializable.ReadRawJSON(strings.NewReader(`{"file":{"$ref":"resource://r1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	action, err = selectTool(&externaltool.Definition{Name: "tool", MessageType: toolType}, "c2", args.(serializable.VMap))
	if err != nil {
		t.Fatalf("selectTool: %v", err)
	}
	if file, _ := serializable.GetMapValue[serializable.VMap](action.input, "file"); file == nil {
		t.Errorf("a tool's file argument is %#v, want the map the model wrote", action.input)
	}
}
