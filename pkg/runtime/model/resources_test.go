package model

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func TestDecideResourceContentRenderMode(t *testing.T) {
	text := func(size int64, showInFull bool) resource.Summary {
		return resource.Summary{MediaType: "text/plain", Size: optional.Of(size), ShowInFull: showInFull}
	}
	overCap := int64(DefaultResourceTextCap*4 + 8)
	tests := []struct {
		name     string
		summary  resource.Summary
		takes    bool
		maxBytes int64
		want     ResourceContentRenderMode
	}{
		{"a type the model does not take is omitted", text(10, false), false, 0, ResourceContentOmitUnsupportedType},
		{"content over the size limit is omitted", resource.Summary{MediaType: "image/png", Size: optional.Of[int64](11)}, true, 10, ResourceContentOmitTooLarge},
		{"text over the cap is omitted", text(overCap, false), true, 0, ResourceContentOmitOverTextCap},
		{"text shown in full is rendered over the cap", text(overCap, true), true, 0, ResourceContentRender},
		{"content within the limits is rendered", resource.Summary{MediaType: "image/png", Size: optional.Of[int64](10)}, true, 10, ResourceContentRender},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := DecideResourceContentRenderMode(test.summary, test.takes, test.maxBytes); got != test.want {
				t.Errorf("mode = %v, want %v", got, test.want)
			}
		})
	}
}

// A resource's content is rendered where it is first referred to, and only
// there. A link has no content mesh has, and renders its summary alone.
func TestRenderInstructionRendersContentWhereFirstReferred(t *testing.T) {
	note := assettest.New("a1", "text/plain", []byte("hello"))
	handles := []resource.Handle{
		resource.NewHandle("r1", resource.NewFile(note)),
		resource.NewHandle("r2", resource.NewLink("conn", "doc://1", "doc", "", "text/plain", optional.Uninitialized[int64](), nil, false)),
	}
	resources := NewResources(handles, nil)
	parts := []MessagePart{
		NewUserMessagePart(serializable.NewList(resource.Reference("r1"), resource.Reference("r2"))),
		NewToolOutputPart("c1", []serializable.Value{resource.Reference("r1")}, false),
	}
	if err := resources.LoadContent(t.Context(), parts); err != nil {
		t.Fatal(err)
	}

	encoding := resources.forEncoding()
	first, err := encoding.RenderInstruction("r1", ResourceLocationInput)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.Content) != "hello" {
		t.Errorf("first reference content = %q, want hello", first.Content)
	}
	link, err := encoding.RenderInstruction("r2", ResourceLocationInput)
	if err != nil || link.Content != nil || link.Summary.Name != "doc" {
		t.Errorf("link = %+v, %v, want its summary alone", link, err)
	}
	later, err := encoding.RenderInstruction("r1", ResourceLocationToolResult)
	if err != nil || later.Content != nil || later.Summary.Kind != resource.KindFile {
		t.Errorf("later reference = %+v, %v, want the summary alone", later, err)
	}

	// The next encoding starts again.
	if again, _ := resources.forEncoding().RenderInstruction("r1", ResourceLocationInput); string(again.Content) != "hello" {
		t.Errorf("next encoding's first reference content = %q, want hello", again.Content)
	}
}

// Content the model cannot render is not read, and the instruction says why.
func TestRenderInstructionOmitsContentTheModelCannotRender(t *testing.T) {
	image := assettest.New("a1", "image/png", []byte("png"))
	resources := NewResources([]resource.Handle{resource.NewHandle("r1", resource.NewFile(image))}, func(resource.Summary, ResourceLocation) ResourceContentRenderMode {
		return ResourceContentOmitTooLarge
	})
	parts := []MessagePart{NewUserMessagePart(resource.Reference("r1"))}
	if err := resources.LoadContent(t.Context(), parts); err != nil {
		t.Fatal(err)
	}
	if image.Opened() != 0 {
		t.Errorf("the asset was opened %d times, want none", image.Opened())
	}
	instruction, err := resources.forEncoding().RenderInstruction("r1", ResourceLocationInput)
	if err != nil || instruction.Content != nil || instruction.ContentMode != ResourceContentOmitTooLarge {
		t.Errorf("instruction = %+v, %v, want too large with no content", instruction, err)
	}
	if element := ResourceElement(instruction, err); !strings.Contains(element, "too large") {
		t.Errorf("element %q does not say it is too large", element)
	}
}

// Content that was deleted renders as no longer available. A handle with no
// resource, and a resource only for the user, render as not available.
func TestRenderInstructionOfMissingResources(t *testing.T) {
	deleted := assettest.New("a1", "image/png", []byte("png"))
	deleted.Deleted = true
	forUser := assettest.New("a2", "image/png", []byte("png"))
	resources := NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewFile(deleted)),
		resource.NewHandle("r2", resource.NewToolMedia(forUser, "conn", true)),
	}, nil)
	parts := []MessagePart{NewUserMessagePart(serializable.NewList(resource.Reference("r1"), resource.Reference("r2")))}
	if err := resources.LoadContent(t.Context(), parts); err != nil {
		t.Fatal(err)
	}
	encoding := resources.forEncoding()

	instruction, err := encoding.RenderInstruction("r1", ResourceLocationInput)
	if !errors.Is(err, resource.ErrContentNotFound) {
		t.Errorf("deleted content error = %v, want ErrContentNotFound", err)
	}
	if element := ResourceElement(instruction, err); !strings.Contains(element, "no longer available") {
		t.Errorf("element %q does not say it is no longer available", element)
	}
	for _, handle := range []string{"r2", "r9"} {
		instruction, err := encoding.RenderInstruction(handle, ResourceLocationInput)
		if !errors.Is(err, ErrResourceNotFound) {
			t.Errorf("%s error = %v, want ErrResourceNotFound", handle, err)
		}
		if element := ResourceElement(instruction, err); !strings.Contains(element, "not available") {
			t.Errorf("element %q does not say %s is not available", element, handle)
		}
	}
	if forUser.Opened() != 0 {
		t.Errorf("the user's asset was opened %d times, want none", forUser.Opened())
	}
}

func TestResourceElement(t *testing.T) {
	readAt := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		instruction ResourceRenderInstruction
		want        string
	}{
		{
			"a file",
			ResourceRenderInstruction{HandleID: "r1", Summary: resource.Summary{Kind: resource.KindFile, Name: "q3.pdf", MediaType: "application/pdf"}},
			"<resource handle=\"r1\" kind=\"file\" name=\"q3.pdf\" mime_type=\"application/pdf\">\n</resource>",
		},
		{
			"a link says how to read it",
			ResourceRenderInstruction{HandleID: "r2", Summary: resource.Summary{Kind: resource.KindLink, Name: "Ada", MediaType: "text/plain", Description: "A person."}},
			"<resource handle=\"r2\" kind=\"link\" name=\"Ada\" mime_type=\"text/plain\">\nA person.\nRead it with read_resource.\n</resource>",
		},
		{
			"a read result says what it read",
			ResourceRenderInstruction{HandleID: "r3", Summary: resource.Summary{Kind: resource.KindReadResult, MediaType: "text/plain", Of: "r2", ReadAt: readAt, Offset: optional.Of(10), Limit: optional.Of(5)}},
			"<resource handle=\"r3\" kind=\"read_result\" mime_type=\"text/plain\" of=\"r2\" read_at=\"2026-10-31T12:00:00Z\" offset=\"10\" limit=\"5\">\n</resource>",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ResourceElement(test.instruction, nil); got != test.want {
				t.Errorf("element = %q, want %q", got, test.want)
			}
		})
	}
}

func TestResourceHandles(t *testing.T) {
	value := serializable.NewMap(
		serializable.ObjectProperty{Key: "a", Value: resource.Reference("r2")},
		serializable.ObjectProperty{Key: "b", Value: serializable.NewList(
			resource.Reference("r1"),
			serializable.NewReference("attachment", "x"),
			resource.Reference("r2"),
		)},
	)
	got := ResourceHandles(value)
	if strings.Join(got, ",") != "r2,r1" {
		t.Errorf("handles = %v, want [r2 r1]", got)
	}
}

// With its content shown, a text resource is its text in its element and a
// media resource a label for its block. A read result is its content alone.
func TestResourceElementWithContent(t *testing.T) {
	tests := []struct {
		name        string
		instruction ResourceRenderInstruction
		want        string
	}{
		{
			"text in its element",
			ResourceRenderInstruction{HandleID: "r1", Referable: true, Summary: resource.Summary{Name: "main.rs", MediaType: "text/x-rust"}, Content: []byte("fn main() {}")},
			"<resource handle=\"r1\" name=\"main.rs\">\nfn main() {}\n</resource>",
		},
		{
			"a label for media",
			ResourceRenderInstruction{HandleID: "r2", Referable: true, Summary: resource.Summary{MediaType: "image/png"}, Content: []byte("png")},
			"<resource handle=\"r2\"/>",
		},
		{
			"a read's text alone",
			ResourceRenderInstruction{HandleID: "r3", Summary: resource.Summary{Kind: resource.KindReadResult, MediaType: "text/plain", Of: "r2"}, Content: []byte("hello")},
			"hello",
		},
		{
			"no label for a read's media",
			ResourceRenderInstruction{HandleID: "r4", Summary: resource.Summary{Kind: resource.KindReadResult, MediaType: "image/png", Of: "r2"}, Content: []byte("png")},
			"",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ResourceElement(test.instruction, nil); got != test.want {
				t.Errorf("element = %q, want %q", got, test.want)
			}
		})
	}
}

// A read result the model can't be shown says to read a smaller part of what
// it read, since its own handle can't be read.
func TestATooLargeReadSaysToReadLess(t *testing.T) {
	instruction := ResourceRenderInstruction{
		HandleID:    "r3",
		Summary:     resource.Summary{Kind: resource.KindReadResult, MediaType: "image/png", Of: "r2"},
		ContentMode: ResourceContentOmitTooLarge,
	}
	if got := ResourceElement(instruction, nil); !strings.Contains(got, "Read a smaller part of r2.") {
		t.Errorf("element %q does not say to read a smaller part of r2", got)
	}
}

// The model is told it may not refer to a read result, so the instruction
// says so.
func TestARenderInstructionSaysWhetherTheHandleIsReferable(t *testing.T) {
	note := assettest.New("a1", "text/plain", []byte("hello"))
	resources := NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewFile(note)),
		resource.NewHandle("r2", resource.NewReadResult(note, "r1", time.Now(), optional.Uninitialized[int](), optional.Uninitialized[int]())),
	}, nil)
	parts := []MessagePart{NewToolOutputPart("c1", []serializable.Value{resource.Reference("r1"), resource.Reference("r2")}, false)}
	if err := resources.LoadContent(t.Context(), parts); err != nil {
		t.Fatal(err)
	}
	encoding := resources.forEncoding()
	for handle, want := range map[string]bool{"r1": true, "r2": false} {
		instruction, err := encoding.RenderInstruction(handle, ResourceLocationToolResult)
		if err != nil || instruction.Referable != want {
			t.Errorf("%s referable = %v, %v, want %v", handle, instruction.Referable, err, want)
		}
	}
}

func TestToolOutputText(t *testing.T) {
	resources := NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewToolMedia(assettest.New("a1", "image/png", []byte("png")), "conn", false)),
		resource.NewHandle("r2", resource.NewFile(assettest.New("a2", "text/markdown", []byte("# Note")))),
	}, func(summary resource.Summary, _ ResourceLocation) ResourceContentRenderMode {
		if resource.IsText(summary.MediaType) {
			return ResourceContentRender
		}
		return ResourceContentOmitUnsupportedType
	})
	output := []serializable.Value{
		serializable.VString("found it"),
		resource.Reference("r1"),
		resource.Reference("r2"),
		resource.Reference("r9"),
		serializable.NewMap(serializable.ObjectProperty{Key: "n", Value: serializable.VInt(1)}),
	}
	if err := resources.LoadContent(t.Context(), []MessagePart{NewToolOutputPart("c1", output, false)}); err != nil {
		t.Fatal(err)
	}

	text, err := ToolOutputText("c1", resources.forEncoding(), output)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<tool_call_results tool_call_id="c1">found it</tool_call_results>`,
		"<resource handle=\"r1\" kind=\"tool_media\" mime_type=\"image/png\">\nIts content cannot be shown here.\n</resource>",
		"<resource handle=\"r2\">\n# Note\n</resource>",
		"<resource handle=\"r9\">\nThis resource is not available.\n</resource>",
		`<tool_call_results tool_call_id="c1">{"n":1}</tool_call_results>`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q does not hold %q", text, want)
		}
	}
}
