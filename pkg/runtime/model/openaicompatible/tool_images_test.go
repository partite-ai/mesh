package openaicompatible

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A tool message holds text only, so an image a tool returns goes in a user
// message after the results of every call of the reply, after its label. The
// input after the results joins that message.
func TestAToolsImageFollowsTheToolResults(t *testing.T) {
	resources := model.NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewToolMedia(assettest.New("a1", "image/png", []byte("PNG")), "conn", false)),
	}, resourceContentRenderMode)
	withImage := model.NewToolOutputPart("call_1", []serializable.Value{resource.Reference("r1")}, false)
	if err := resources.LoadContent(context.Background(), []model.MessagePart{withImage}); err != nil {
		t.Fatal(err)
	}

	var encoder partEncoder
	model.NewResourcesPart(resources).EncodeMessagePart(&encoder)
	encoder.EncodeModelResponsePart(&modelResponseToolCall{id: "call_1", name: "image", input: serializable.NewMap()})
	encoder.EncodeModelResponsePart(&modelResponseToolCall{id: "call_2", name: "echo", input: serializable.NewMap()})
	withImage.EncodeMessagePart(&encoder)
	encoder.EncodeToolOutput("call_2", []serializable.Value{serializable.VString("echoed")}, false)
	encoder.EncodeUserPromptPart(serializable.VString("what does it say?"))

	messages, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"role": "assistant", "tool_calls": []any{
			map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "image", "arguments": "{}"}},
			map[string]any{"id": "call_2", "type": "function", "function": map[string]any{"name": "echo", "arguments": "{}"}},
		}},
		{"role": "tool", "tool_call_id": "call_1", "content": `<tool_call_results tool_call_id="call_1"><resource handle="r1"/> [image follows the tool results]</tool_call_results>`},
		{"role": "tool", "tool_call_id": "call_2", "content": `<tool_call_results tool_call_id="call_2">echoed</tool_call_results>`},
		{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": `<resource handle="r1"/>`},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,UE5H"}},
			map[string]any{"type": "text", "text": "what does it say?"},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("messages:\n%s", gotJSON)
	}
}
