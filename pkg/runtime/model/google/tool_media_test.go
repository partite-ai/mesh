package google

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// An image in a tool result is put in the function response's parts, with no
// display name, and its label in the output says which part it is. The Gemini API ignores
// display names, so a $ref to one fails.
func TestAnImageInAToolResultIsAMediaPartWithoutAReference(t *testing.T) {
	resources := model.NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewToolMedia(assettest.New("a1", "image/png", []byte("png")), "conn", false)),
	}, resourceContentRenderMode)
	toolOutput := model.NewToolOutputPart("call_1", []serializable.Value{serializable.VString("here"), resource.Reference("r1")}, false)
	if err := resources.LoadContent(context.Background(), []model.MessagePart{toolOutput}); err != nil {
		t.Fatal(err)
	}

	var encoder partEncoder
	model.NewResourcesPart(resources).EncodeMessagePart(&encoder)
	encoder.EncodeUserPromptPart(serializable.VString("show me"))
	encoder.EncodeModelResponsePart(&modelResponseToolCall{id: "call_1", name: "image", input: serializable.NewMap()})
	toolOutput.EncodeMessagePart(&encoder)

	contents, _, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	response := contents[len(contents)-1].Parts[0].FunctionResponse
	if response == nil || len(response.Parts) != 1 {
		t.Fatalf("function response %+v, want one media part", response)
	}
	blob := response.Parts[0].InlineData
	if blob.MIMEType != "image/png" || string(blob.Data) != "png" || blob.DisplayName != "" {
		t.Fatalf("media part %+v, want the image with no display name", blob)
	}
	output, _ := response.Response["output"].([]any)
	if len(output) != 2 || output[0] != `<tool_call_results tool_call_id="call_1">here</tool_call_results>` || output[1] != `<resource handle="r1"/> [image/png, media part 1 of this response]` {
		t.Fatalf("output %#v", response.Response["output"])
	}
}
