package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A resource referred to in the input follows the input, as its element and
// its content. In a tool result, an image is an image block.
func TestResourcesAreShownWhereReferred(t *testing.T) {
	contents := map[string]*resource.Content{
		"img": {MimeType: "image/png", Blob: []byte("png")},
	}
	resources := model.NewResources(context.Background(), []*resource.Resource{
		{Handle: "r1", Descriptor: resource.Descriptor{Source: resource.SourceAsset, URI: resource.AssetURI("img"), Name: "photo.png", MimeType: "image/png"}},
		{Handle: "r2", Descriptor: resource.Descriptor{Source: resource.MCPSource("conn"), URI: "doc://2", Name: "doc", MimeType: "text/plain"}},
	}, func(ctx context.Context, id string) (*resource.Content, error) {
		if content, ok := contents[id]; ok {
			return content, nil
		}
		return nil, fmt.Errorf("no asset %s", id)
	}, 0)

	var encoder partEncoder
	encoder.EncodeResources(resources)
	encoder.EncodeUserPromptPart(serializable.NewMap(
		serializable.ObjectProperty{Key: "photo", Value: resource.Reference("r1")},
	))
	encoder.EncodeToolOutput("call_1", []serializable.Value{
		resource.Reference("r2"),
		resource.AssetReference("img"),
	}, false)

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
	if len(result) != 2 || result[0].Type != "text" || result[1].Type != "image" {
		t.Fatalf("tool result = %+v, want r2's element then an image", result)
	}
	if !strings.Contains(result[0].Text, `handle="r2"`) || strings.Contains(result[0].Text, "doc://2") {
		t.Errorf("tool result element = %q", result[0].Text)
	}
}
