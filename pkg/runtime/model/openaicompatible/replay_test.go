package openaicompatible

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A reply with reasoning, text and two tool calls is sent back as one assistant
// message that holds all of it, and each tool call appears once.
func TestAReplyIsReplayedAsOneAssistantMessage(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"Looking.","reasoning_content":"Two lookups.","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"}},{"id":"c2","type":"function","function":{"name":"g","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})

	question := model.NewUserMessagePart(serializable.VString("hi"))
	reply, err := m.HandleRequest(context.Background(), model.NewRequest(question))
	if err != nil {
		t.Fatal(err)
	}

	// The first result is an error, which must end the reply like any other.
	history := []model.MessagePart{question}
	for _, part := range reply {
		history = append(history, part)
	}
	history = append(history,
		model.NewToolOutputPart("c1", []serializable.Value{serializable.VString("failed")}, true),
		model.NewToolOutputPart("c2", []serializable.Value{serializable.VString("b")}, false))
	for _, part := range reply {
		history = append(history, part)
	}

	if _, err := m.HandleRequest(context.Background(), model.NewRequest(history...)); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Role             string `json:"role"`
			Content          any    `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				ID string `json:"id"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}

	var roles []string
	for _, msg := range body.Messages {
		roles = append(roles, msg.Role)
		if msg.Role != "assistant" {
			continue
		}
		if msg.Content != "Looking." || msg.ReasoningContent != "Two lookups." {
			t.Errorf("assistant message has content %v and reasoning %q", msg.Content, msg.ReasoningContent)
		}
		if len(msg.ToolCalls) != 2 || msg.ToolCalls[0].ID != "c1" || msg.ToolCalls[1].ID != "c2" {
			t.Errorf("assistant message has tool calls %+v; want c1 and c2 once each", msg.ToolCalls)
		}
	}
	want := []string{"user", "assistant", "tool", "tool", "assistant"}
	if len(roles) != len(want) {
		t.Fatalf("messages have roles %v; want %v", roles, want)
	}
	for i := range want {
		if roles[i] != want[i] {
			t.Fatalf("messages have roles %v; want %v", roles, want)
		}
	}
}
