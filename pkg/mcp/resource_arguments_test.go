package mcp

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func conversationResources() []resource.Handle {
	link := func(uri, mediaType string, userOnly bool) resource.Resource {
		return resource.NewLink("conn", uri, "", "", mediaType, optional.Uninitialized[int64](), nil, userOnly)
	}
	return []resource.Handle{
		resource.NewHandle("r1", link("img://1", "image/png", false)),
		resource.NewHandle("r2", link("report://2", "application/vnd.example.report+json", false)),
		resource.NewHandle("r3", resource.NewFile(assettest.New("a3", "image/png", []byte("png")))),
		resource.NewHandle("r4", link("img://4", "image/png", true)),
	}
}

// A tool is offered once the conversation holds, for each of its resource
// parameters, a resource with a URI of a type the parameter takes.
func TestCanTakeResources(t *testing.T) {
	resources := conversationResources()
	for _, tc := range []struct {
		parameters map[string][]string
		want       bool
	}{
		{nil, true},
		{map[string][]string{"image": {"image/*"}}, true},
		{map[string][]string{"image": {"image/*"}, "report": {"application/pdf"}}, false},
		{map[string][]string{"audio": {"audio/*"}}, false},
	} {
		if got := canTakeResources(tc.parameters, resource.ArgumentMediaTypes(resources)); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.parameters, got, tc.want)
		}
	}
	// A resource mesh made opens no tool, and neither does one only for the
	// user.
	if canTakeResources(map[string][]string{"image": {"image/png"}}, resource.ArgumentMediaTypes(resources[2:])) {
		t.Error("a resource mesh made, or one only for the user, opened a tool")
	}
}

// A resource another connection returned is handed over too: tools may agree
// to share references to a thing they can each resolve.
func TestResolveResourceArgumentsTakesAnyConnectionsResource(t *testing.T) {
	resources := []resource.Handle{resource.NewHandle("r1", resource.NewEmbedded(
		assettest.New("a1", "image/png", []byte("png")), "elsewhere", "img://9", "", nil, optional.Uninitialized[time.Time](), false,
	))}
	args := serializable.NewMap(serializable.ObjectProperty{Key: "image", Value: serializable.VString("r1")})
	resolved, err := resolveResourceArguments(context.Background(), resourcesConversation{handles: resources}, map[string][]string{"image": {"image/*"}}, args)
	if err != nil {
		t.Fatal(err)
	}
	if uri, _ := serializable.GetMapValue[string](resolved, "image"); uri != "img://9" {
		t.Errorf("image = %q, want the embedded resource's URI", uri)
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

	resolved, err := resolveResourceArguments(context.Background(), resourcesConversation{handles: conversationResources()}, parameters, args)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := serializable.AppendRawJSON(nil, resolved)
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
		"r4",      // only for the user, so the agent never saw it
		"img://1", // a URI, not a handle
	} {
		args := serializable.NewMap(serializable.ObjectProperty{Key: "image", Value: serializable.VString(handle)})
		_, err := resolveResourceArguments(context.Background(), resourcesConversation{handles: conversationResources()}, parameters, args)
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

// The noted schema keeps every other property as it was, a "$ref" and its
// siblings included.
func TestNotedMessageTypeNotesResourceParameters(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{
		"type": "object",
		"properties": {
			"image": {"type": "string", "description": "The picture."},
			"report": {"type": "string"},
			"caption": {"type": "string"},
			"spec": {"$ref": "#/$defs/Spec", "description": "The spec."}
		},
		"$defs": {"Spec": {"type": "string"}}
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
		`"caption":{"type":"string"},"spec":{"$ref":"#/$defs/Spec","description":"The spec."}}`
	if string(encoded) != want {
		t.Errorf("properties = %s\nwant %s", encoded, want)
	}
}
