package mesh

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestVisibleResourceTools(t *testing.T) {
	server := resource.MCPSource("conn")
	held := func(handle, mimeType, source string) *resource.Resource {
		return &resource.Resource{Handle: handle, Descriptor: resource.Descriptor{Source: source, URI: "x://" + handle, MimeType: mimeType}}
	}
	tools := []*externaltool.Definition{
		{Name: "compare", ResourceParameters: map[string][]string{"left": {"image/*"}, "right": {"application/pdf"}}},
		{Name: "resize", ResourceParameters: map[string][]string{"image": {"image/png"}}},
		{Name: "summarize", ResourceParameters: map[string][]string{"report": {"application/pdf"}}},
		{Name: "transcribe", ResourceParameters: map[string][]string{"audio": {"audio/*"}}},
	}

	names := func(resources ...*resource.Resource) string {
		var out []string
		for _, def := range visibleResourceTools(tools, resources) {
			out = append(out, def.Name)
		}
		return strings.Join(out, ",")
	}

	if got := names(); got != "" {
		t.Errorf("with no resources, visible = %q, want none", got)
	}
	// A resource mesh made opens no tool, but it can be read.
	if got := names(held("r1", "image/png", resource.SourceAsset)); got != "read_resource" {
		t.Errorf("with a resource mesh made, visible = %q, want read_resource", got)
	}

	png := held("r1", "image/png", server)
	pdf := held("r2", "application/pdf", server)
	if got := names(png); got != "resize,read_resource" {
		t.Errorf("with an image, visible = %q", got)
	}
	// compare needs both, so it becomes visible with r2, after resize. What
	// was visible keeps its place as the conversation grows.
	if got := names(png, pdf); got != "resize,read_resource,compare,summarize" {
		t.Errorf("with an image and a PDF, visible = %q", got)
	}
	// The other way round, summarize comes first, and compare and resize,
	// both made visible by r2, keep their listed order.
	if got := names(held("r1", "application/pdf", server), held("r2", "image/png", server)); got != "summarize,read_resource,compare,resize" {
		t.Errorf("with a PDF then an image, visible = %q", got)
	}
}

// A history defines each visible tool once, at the point it became visible.
func TestNewToolDefinitions(t *testing.T) {
	visible := []*externaltool.Definition{{Name: "resize"}, {Name: "read_resource"}}
	names := func(parts []model.MessagePart) string {
		var out []string
		for _, part := range parts {
			out = append(out, part.(model.ToolDefinitionPart).Name)
		}
		return strings.Join(out, ",")
	}

	if got := names(newToolDefinitions(nil, visible)); got != "resize,read_resource" {
		t.Errorf("first definitions = %q", got)
	}

	history := []model.MessagePart{
		model.NewUserMessagePart(serializable.VString("hi")),
		model.NewToolDefinitionPart("read_resource", "", nil),
	}
	added := newToolDefinitions(history, visible)
	if got := names(added); got != "resize" {
		t.Errorf("definitions = %q; want resize alone", got)
	}
	if got := newToolDefinitions(append(history, added...), visible); len(got) != 0 {
		t.Errorf("tools already defined were defined again: %q", names(got))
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
