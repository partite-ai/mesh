package mcp

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func conversationResources() []*resource.Resource {
	server := resource.MCPSource("conn")
	return []*resource.Resource{
		{Handle: "r1", Descriptor: resource.Descriptor{Source: server, URI: "img://1", MimeType: "image/png"}},
		{Handle: "r2", Descriptor: resource.Descriptor{Source: server, URI: "report://2", MimeType: "application/vnd.example.report+json"}},
		{Handle: "r3", Descriptor: resource.Descriptor{Source: resource.SourceAsset, URI: resource.AssetURI("a"), MimeType: "image/png"}},
	}
}

// A tool is offered once the conversation holds, for each of its resource
// parameters, a resource a server returned of a type the parameter takes.
func TestCanTakeResources(t *testing.T) {
	held := conversationResources()
	for _, tc := range []struct {
		parameters map[string][]string
		want       bool
	}{
		{nil, true},
		{map[string][]string{"image": {"image/*"}}, true},
		{map[string][]string{"image": {"image/*"}, "report": {"application/pdf"}}, false},
		{map[string][]string{"audio": {"audio/*"}}, false},
	} {
		if got := canTakeResources(tc.parameters, held); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.parameters, got, tc.want)
		}
	}
	// A resource mesh made opens no tool.
	if canTakeResources(map[string][]string{"image": {"image/png"}}, held[2:]) {
		t.Error("a resource mesh made opened a tool")
	}
}

// The resource parameters a tool URL names are read back by the call.
func TestResourceParametersRideOnTheToolURL(t *testing.T) {
	parameters := map[string][]string{"image": {"image/png", "image/jpeg"}, "report": {"application/vnd.example+json"}}
	query := url.Values{"h": {"x"}}
	addResourceParameters(query, parameters)
	toolURL := &url.URL{Scheme: "mcp", Host: "c1", Path: "/compare", RawQuery: query.Encode()}
	parsed, err := url.Parse(toolURL.String())
	if err != nil {
		t.Fatal(err)
	}
	if got := resourceParametersFromURL(parsed); !reflect.DeepEqual(got, parameters) {
		t.Errorf("read back %v, want %v", got, parameters)
	}
	if got := resourceParametersFromURL(&url.URL{Scheme: "mcp", Path: "/x"}); got != nil {
		t.Errorf("a URL with none: %v", got)
	}
}

func TestResolveResourceArguments(t *testing.T) {
	parameters := map[string][]string{"image": {"image/*"}}
	args := serializable.NewMap(
		serializable.ObjectProperty{Key: "image", Value: serializable.VString("r1")},
		serializable.ObjectProperty{Key: "caption", Value: serializable.VString("r2")},
	)

	resolved, err := resolveResourceArguments(conversationResources(), parameters, args)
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
	parameters := map[string][]string{"image": {"image/*"}}
	for _, handle := range []string{
		"r9",      // no such resource
		"r2",      // the wrong media type
		"r3",      // made by mesh, so no server can read it
		"img://1", // a URI, not a handle
	} {
		args := serializable.NewMap(serializable.ObjectProperty{Key: "image", Value: serializable.VString(handle)})
		_, err := resolveResourceArguments(conversationResources(), parameters, args)
		shown, ok := errors.AsT[errors.ErrorWithMessage](err)
		if !ok {
			t.Errorf("handle %q: %v, want an error shown to the agent", handle, err)
			continue
		}
		if !strings.Contains(shown.ErrorMessage(), "It takes: r1") {
			t.Errorf("refusing %q: %v; want it to list r1", handle, err)
		}
	}
}

func TestNotedMessageTypeNotesResourceParameters(t *testing.T) {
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
	noted := notedMessageType{MessageType: schema, parameters: map[string][]string{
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
