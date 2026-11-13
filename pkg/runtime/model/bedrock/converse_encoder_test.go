package bedrock

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestConverseSendsInstructionsAsSystemBlocks(t *testing.T) {
	p, rec := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: novaID}, model.ModelOptions{})
	body := lastBody(t, m, rec,
		model.NewIdentityPart("You are a test agent."),
		model.NewTaskInstructionsPart("Look things up."),
		model.NewSystemInstructionsPart("response_instructions", "Call answer to finish."),
		hello(),
	)
	want := []any{map[string]any{"text": "You are a test agent.\n\n" +
		"<response_instructions>Call answer to finish.</response_instructions>\n\n\n" +
		"<task_instructions>\nLook things up.\n\n</task_instructions>\n"}}
	if got := body["system"]; !reflect.DeepEqual(got, want) {
		t.Errorf("system = %#v, want %#v", got, want)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 1 {
		t.Errorf("messages = %v, want only the user message", messages)
	}
}

func TestConverseSendsToolsAndToolResults(t *testing.T) {
	p, rec := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: novaID}, model.ModelOptions{})
	body := lastBody(t, m, rec,
		toolPart("resize"),
		hello(),
		converseToolUse{id: "tooluse_1", name: "resize", input: serializable.NewMap()},
		model.NewToolOutputPart("tooluse_1", []serializable.Value{serializable.VString("too big")}, true),
	)
	wantTools := []any{map[string]any{"toolSpec": map[string]any{
		"name":        "resize",
		"description": "the resize tool",
		"inputSchema": map[string]any{"json": map[string]any{"type": "object"}},
	}}}
	toolConfig, _ := body["toolConfig"].(map[string]any)
	if got := toolConfig["tools"]; !reflect.DeepEqual(got, wantTools) {
		t.Errorf("tools = %#v, want %#v", got, wantTools)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages = %#v, want user, assistant, user", messages)
	}
	wantResult := map[string]any{"role": "user", "content": []any{map[string]any{"toolResult": map[string]any{
		"toolUseId": "tooluse_1",
		"status":    "error",
		"content":   []any{map[string]any{"text": "ERROR: <tool_call_results tool_call_id=\"tooluse_1\">too big</tool_call_results>"}},
	}}}}
	if got := messages[2]; !reflect.DeepEqual(got, wantResult) {
		t.Errorf("last message = %#v, want %#v", got, wantResult)
	}
}

// Bedrock rejects reasoning in the history of some models. Llama 4 Maverick
// answers HTTP 400.
func TestReasoningGoesBackOnlyToTheModelThatWroteIt(t *testing.T) {
	answer := []model.MessagePart{
		hello(),
		converseReasoning{text: "I should greet.", wireID: gptOSSID},
		converseText{text: "Hi."},
		model.NewUserMessagePart(serializable.VString("again")),
	}

	p, rec := converseServer(t, converseAnswer)
	writer := newTestModel(t, p, &model.ProfileConfig{Model: gptOSSID}, model.ModelOptions{})
	lastBody(t, writer, rec, answer...)
	if !bytes.Contains(rec.LastBody(), []byte(`"reasoningContent":{"reasoningText":{"text":"I should greet."}}`)) {
		t.Errorf("the request to the model that wrote the reasoning has no reasoning: %s", rec.LastBody())
	}

	other := newTestModel(t, p, &model.ProfileConfig{Model: maverickID}, model.ModelOptions{})
	lastBody(t, other, rec, answer...)
	if bytes.Contains(rec.LastBody(), []byte("reasoningContent")) {
		t.Errorf("the request to another model has reasoning: %s", rec.LastBody())
	}
	if !bytes.Contains(rec.LastBody(), []byte(`"text":"Hi."`)) {
		t.Errorf("the request to another model lost the text of the answer: %s", rec.LastBody())
	}
}

// An image a tool returns is put in the tool result as an image block after its
// label, for Amazon Nova. A model that takes no image in a tool result is told
// it cannot be shown.
func TestAToolsImageIsAnImageBlockForAModelThatTakesOne(t *testing.T) {
	for _, test := range []struct {
		modelID string
		want    []any
	}{
		{novaID, []any{
			map[string]any{"text": `<resource handle="r1"/>`},
			map[string]any{"image": map[string]any{"format": "png", "source": map[string]any{"bytes": "UE5H"}}},
		}},
		{maverickID, []any{
			map[string]any{"text": "<resource handle=\"r1\" kind=\"tool_media\" mime_type=\"image/png\">\nIts content cannot be shown here.\n</resource>"},
		}},
	} {
		t.Run(test.modelID, func(t *testing.T) {
			p, rec := converseServer(t, converseAnswer)
			m := newTestModel(t, p, &model.ProfileConfig{Model: test.modelID}, model.ModelOptions{})
			resources := model.NewResources([]resource.Handle{
				resource.NewHandle("r1", resource.NewToolMedia(assettest.New("a1", "image/png", []byte("PNG")), "conn", false)),
			}, m.ResourceContentRenderMode)
			output := model.NewToolOutputPart("tooluse_1", []serializable.Value{resource.Reference("r1")}, false)
			if err := resources.LoadContent(context.Background(), []model.MessagePart{output}); err != nil {
				t.Fatal(err)
			}
			body := lastBody(t, m, rec, model.NewResourcesPart(resources), hello(),
				converseToolUse{id: "tooluse_1", name: "image", input: serializable.NewMap()}, output)

			messages, _ := body["messages"].([]any)
			if len(messages) != 3 {
				t.Fatalf("messages = %#v, want user, assistant, user", messages)
			}
			content, _ := messages[2].(map[string]any)["content"].([]any)
			result, _ := content[0].(map[string]any)["toolResult"].(map[string]any)
			if got := result["content"]; !reflect.DeepEqual(got, test.want) {
				t.Errorf("tool result content = %#v, want %#v", got, test.want)
			}
		})
	}
}
