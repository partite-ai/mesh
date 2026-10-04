package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

var takesImagesAndText = ContentLimits{
	Takes: func(mediaType string) bool {
		return strings.HasPrefix(mediaType, "image/") || resource.IsText(mediaType)
	},
	Fits: func(content *resource.Content) bool { return len(content.Blob) <= 10 },
}

func testResources(contents map[string]*resource.Content, held ...*resource.Resource) *Resources {
	return NewResources(context.Background(), held, func(ctx context.Context, id string) (*resource.Content, error) {
		if content, ok := contents[id]; ok {
			return content, nil
		}
		return nil, fmt.Errorf("no asset %s", id)
	}, 10)
}

func heldAsset(handle, assetID, mimeType string) *resource.Resource {
	return &resource.Resource{Handle: handle, Descriptor: resource.Descriptor{
		Source: resource.SourceAsset, URI: resource.AssetURI(assetID), Name: handle + ".file", MimeType: mimeType,
	}}
}

func TestShowInInput(t *testing.T) {
	fromServer := &resource.Resource{Handle: "r1", Descriptor: resource.Descriptor{
		Source: resource.MCPSource("conn"), URI: "doc://1", Name: "doc", MimeType: "text/plain",
	}}
	contents := map[string]*resource.Content{
		"small-text":  {MimeType: "text/plain", Text: "hello"},
		"long-text":   {MimeType: "text/plain", Text: strings.Repeat("a", 100)},
		"small-image": {MimeType: "image/png", Blob: []byte("png")},
		"big-image":   {MimeType: "image/png", Blob: []byte("a much larger png")},
		"pdf":         {MimeType: "application/pdf", Blob: []byte("pdf")},
	}
	resources := testResources(contents)

	tests := []struct {
		name        string
		held        *resource.Resource
		wantContent bool
		wantNote    string
	}{
		{"a server resource shows its element only", fromServer, false, ""},
		{"small text shows its content", heldAsset("r2", "small-text", "text/plain"), true, ""},
		{"text over the cap says how to read it", heldAsset("r3", "long-text", "text/plain"), false, "about 25 tokens"},
		{"a small image shows its content", heldAsset("r4", "small-image", "image/png"), true, ""},
		{"an image over the limit says so", heldAsset("r5", "big-image", "image/png"), false, "too large"},
		{"a type the model does not take says so", heldAsset("r6", "pdf", "application/pdf"), false, "cannot be shown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			shown, err := resources.ShowInInput(test.held, takesImagesAndText)
			if err != nil {
				t.Fatal(err)
			}
			if (shown.Content != nil) != test.wantContent {
				t.Errorf("content = %v, want content: %v", shown.Content, test.wantContent)
			}
			if !strings.Contains(shown.Element, `handle="`+test.held.Handle+`"`) {
				t.Errorf("element %q does not name the handle", shown.Element)
			}
			if test.wantNote != "" && !strings.Contains(shown.Element, test.wantNote) {
				t.Errorf("element %q does not say %q", shown.Element, test.wantNote)
			}
			if strings.Contains(shown.Element, test.held.URI) {
				t.Errorf("element %q shows the URI", shown.Element)
			}
		})
	}
}

func TestResourceElement(t *testing.T) {
	held := &resource.Resource{Handle: "r1", Descriptor: resource.Descriptor{
		Name: "report", MimeType: "application/pdf", Description: "Q3 report",
	}}
	want := "<resource handle=\"r1\" name=\"report\" mime_type=\"application/pdf\">\nQ3 report\nRead it in parts.\n</resource>"
	if got := ResourceElement(held, "Read it in parts."); got != want {
		t.Errorf("element = %q, want %q", got, want)
	}
}

func TestResourceHandles(t *testing.T) {
	value := serializable.NewMap(
		serializable.ObjectProperty{Key: "a", Value: resource.Reference("r2")},
		serializable.ObjectProperty{Key: "b", Value: serializable.NewList(
			resource.Reference("r1"),
			resource.AssetReference("x"),
			resource.Reference("r2"),
		)},
	)
	got := ResourceHandles(value)
	if strings.Join(got, ",") != "r2,r1" {
		t.Errorf("handles = %v, want [r2 r1]", got)
	}
}

func TestToolOutput(t *testing.T) {
	held := heldAsset("r1", "img", "image/png")
	resources := testResources(map[string]*resource.Content{
		"img":  {MimeType: "image/png", Blob: []byte("png")},
		"note": {MimeType: "text/markdown", Text: "# Note"},
	}, held)
	output := []serializable.Value{
		serializable.VString("found it"),
		resource.Reference("r1"),
		resource.AssetReference("img"),
		resource.AssetReference("note"),
		resource.Reference("r9"),
		serializable.NewMap(serializable.ObjectProperty{Key: "n", Value: serializable.VInt(1)}),
	}

	items, err := resources.ToolOutputItems(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 6 {
		t.Fatalf("items = %+v, want 6", items)
	}
	if items[0].Text != "found it" || items[2].AssetID != "img" || items[5].Text != `{"n":1}` {
		t.Errorf("items = %+v", items)
	}
	if !strings.Contains(items[1].Text, `handle="r1"`) || !strings.Contains(items[4].Text, "not available") {
		t.Errorf("resource items = %q, %q", items[1].Text, items[4].Text)
	}

	text, err := resources.ToolOutputText(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"found it", CannotShowContent("image/png"), "# Note"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q does not hold %q", text, want)
		}
	}
}
