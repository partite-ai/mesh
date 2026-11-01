package anthropic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A resource referred to in the input follows the input, as its element and
// its content. In a tool result, an image is an image block after its
// resource's element, and a link is its element alone.
func TestResourcesAreShownWhereReferred(t *testing.T) {
	resources := model.NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewFile(&assettest.Asset{AssetID: "a1", Name: "photo.png", MediaType: "image/png", Data: []byte("png")})),
		resource.NewHandle("r2", resource.NewLink("conn", "doc://2", "doc", "", "text/plain", optional.Uninitialized[int64](), nil, false)),
		resource.NewHandle("r3", resource.NewToolMedia(assettest.New("a3", "image/png", []byte("png")), "conn", false)),
	}, resourceContentRenderMode)
	parts := []model.MessagePart{
		model.NewUserMessagePart(serializable.NewMap(
			serializable.ObjectProperty{Key: "photo", Value: resource.Reference("r1")},
		)),
		model.NewToolOutputPart("call_1", []serializable.Value{resource.Reference("r2"), resource.Reference("r3")}, false),
	}
	if err := resources.LoadContent(context.Background(), parts); err != nil {
		t.Fatal(err)
	}

	var encoder partEncoder
	model.NewResourcesPart(resources).EncodeMessagePart(&encoder)
	for _, part := range parts {
		part.EncodeMessagePart(&encoder)
	}

	params, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(params.Messages)
	if err != nil {
		t.Fatal(err)
	}
	var messages []struct {
		Content []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"content"`
	}
	if err := json.Unmarshal(encoded, &messages); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %s", encoded)
	}
	var types []string
	for _, block := range messages[0].Content {
		types = append(types, block.Type)
	}
	if strings.Join(types, ",") != "text,text,image,tool_result" {
		t.Fatalf("blocks = %v, want the input, r1's element and image, then the result: %s", types, encoded)
	}
	if !strings.Contains(messages[0].Content[1].Text, `handle="r1"`) {
		t.Errorf("element = %q", messages[0].Content[1].Text)
	}

	result := messages[0].Content[3].Content
	if len(result) != 3 || result[0].Type != "text" || result[1].Type != "text" || result[2].Type != "image" {
		t.Fatalf("tool result = %+v, want r2's element, r3's element, then an image", result)
	}
	if !strings.Contains(result[0].Text, `handle="r2"`) || strings.Contains(result[0].Text, "doc://2") {
		t.Errorf("tool result element = %q", result[0].Text)
	}
}
