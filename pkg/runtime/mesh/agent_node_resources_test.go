package mesh

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A tool is defined in the history once, at the point it first appears, and
// never when it was in the first call's tool list.
func TestNewToolDefinitions(t *testing.T) {
	tools := []*externaltool.Definition{{Name: "search"}, {Name: "resize"}, {Name: "read_resource"}}
	names := func(parts []model.MessagePart) string {
		var out []string
		for _, part := range parts {
			out = append(out, part.(model.ToolDefinitionPart).Name)
		}
		return strings.Join(out, ",")
	}
	offered := []string{"search"}

	if got := names(newToolDefinitions(nil, offered, tools)); got != "resize,read_resource" {
		t.Errorf("first definitions = %q", got)
	}

	history := []model.MessagePart{
		model.NewUserMessagePart(serializable.VString("hi")),
		model.NewToolDefinitionPart("read_resource", "", nil),
	}
	added := newToolDefinitions(history, offered, tools)
	if got := names(added); got != "resize" {
		t.Errorf("definitions = %q; want resize alone", got)
	}
	if got := newToolDefinitions(append(history, added...), offered, tools); len(got) != 0 {
		t.Errorf("tools already offered were defined again: %q", names(got))
	}
}

// The names of the tools offered on the first call survive being saved with
// the history and read back.
func TestOfferedToolsAreRestored(t *testing.T) {
	history, err := restoreAgentHistory([]serializable.Value{
		entryInputPart(serializable.VString("hi")),
		offeredToolsPart([]string{"search", "respond"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(history.offeredTools, []string{"search", "respond"}) || len(history.parts) != 0 {
		t.Errorf("offered %v with parts %v", history.offeredTools, history.parts)
	}
}

// A tool definition survives being saved in the node state and read back.
func TestToolDefinitionIsRestored(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{"type":"object","properties":{"image":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var enc messageStateEncoder
	model.NewToolDefinitionPart("resize", "Resize an image.", schema).EncodeMessagePart(&enc)
	model.NewToolDefinitionPart("ping", "", nil).EncodeMessagePart(&enc)
	if enc.err != nil {
		t.Fatal(enc.err)
	}
	parts, err := restoreMessageParts(serializable.NewList(enc.vals...))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatalf("restored %d parts, want 2", len(parts))
	}
	resize := parts[0].(model.ToolDefinitionPart)
	encoded, err := json.Marshal(resize.Schema.EncodeJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	if resize.Name != "resize" || resize.Description != "Resize an image." || string(encoded) != `{"properties":{"image":{"type":"string"}},"type":"object"}` {
		t.Errorf("restored = %+v with schema %s", resize, encoded)
	}
	if ping := parts[1].(model.ToolDefinitionPart); ping.Name != "ping" || ping.Schema != nil {
		t.Errorf("restored = %+v", ping)
	}
}
