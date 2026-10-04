package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func conversationResources() *model.Resources {
	server := resource.MCPSource("conn")
	return model.NewResources(context.Background(), []*resource.Resource{
		{Handle: "r1", Descriptor: resource.Descriptor{Source: server, URI: "img://1", MimeType: "image/png"}},
		{Handle: "r2", Descriptor: resource.Descriptor{Source: server, URI: "report://2", MimeType: "application/vnd.example.report+json"}},
		{Handle: "r3", Descriptor: resource.Descriptor{Source: resource.SourceAsset, URI: resource.AssetURI("a"), MimeType: "image/png"}},
	}, nil, 0)
}

func TestResolveResourceArguments(t *testing.T) {
	resources := conversationResources()
	parameters := map[string][]string{"image": {"image/*"}}
	args := serializable.NewMap(
		serializable.ObjectProperty{Key: "image", Value: serializable.VString("r1")},
		serializable.ObjectProperty{Key: "caption", Value: serializable.VString("r2")},
	)

	resolved, err := resolveResourceArguments(resources, parameters, args)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := serializable.AppendJSON(nil, resolved)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"image":"img://1","caption":"r2"}` {
		t.Errorf("resolved = %s, want the handle replaced by its URI and the rest untouched", encoded)
	}
}

func TestResolveResourceArgumentsRefusesBadHandles(t *testing.T) {
	resources := conversationResources()
	parameters := map[string][]string{"image": {"image/*"}}
	for _, handle := range []string{
		"r9",      // no such resource
		"r2",      // the wrong media type
		"r3",      // made by mesh, so no server can read it
		"img://1", // a URI, not a handle
	} {
		args := serializable.NewMap(serializable.ObjectProperty{Key: "image", Value: serializable.VString(handle)})
		_, err := resolveResourceArguments(resources, parameters, args)
		if err == nil {
			t.Errorf("handle %q was accepted", handle)
			continue
		}
		if !strings.Contains(err.Error(), "It takes: r1") {
			t.Errorf("refusing %q: %v; want it to list r1", handle, err)
		}
	}
}

func TestNotedSchemaNotesResourceParameters(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{
		"type": "object",
		"properties": {
			"image": {"type": "string", "description": "The picture."},
			"report": {"type": "string"},
			"caption": {"type": "string"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	noted := notedSchema{schema: schema, parameters: map[string][]string{
		"image":  {"image/png"},
		"report": {"application/pdf", "text/*"},
	}}
	encoded, err := json.Marshal(noted.EncodeJSONSchema()["properties"])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"image":{"type":"string","description":"The picture. Takes the handle of a resource of type image/png."},` +
		`"report":{"type":"string","description":"Takes the handle of a resource of one of these types: application/pdf, text/*."},` +
		`"caption":{"type":"string"}}`
	if string(encoded) != want {
		t.Errorf("properties = %s\nwant %s", encoded, want)
	}
}
