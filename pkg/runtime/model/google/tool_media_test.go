package google

import (
	"context"
	"fmt"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// An image in a tool result goes in the function response's parts, with no
// display name, and the output says which part it is. The Gemini API ignores
// display names, so a $ref to one fails.
func TestAnImageInAToolResultIsAMediaPartWithoutAReference(t *testing.T) {
	resources := model.NewResources(context.Background(), nil, func(ctx context.Context, id string) (*resource.Content, error) {
		if id == "img" {
			return &resource.Content{MimeType: "image/png", Blob: []byte("png")}, nil
		}
		return nil, fmt.Errorf("no asset %s", id)
	}, 0)

	var encoder partEncoder
	encoder.EncodeResources(resources)
	encoder.EncodeUserPromptPart(serializable.VString("show me"))
	encoder.EncodeModelResponsePart(&modelResponseToolCall{id: "call_1", name: "image", input: serializable.NewMap()})
	encoder.EncodeToolOutput("call_1", []serializable.Value{serializable.VString("here"), resource.AssetReference("img")}, false)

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
	if len(output) != 2 || output[0] != "here" || output[1] != "[image/png attached as media part 1 of this response]" {
		t.Fatalf("output %#v", response.Response["output"])
	}
}
