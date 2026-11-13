package openaicompatible

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// The identity, system instructions and task instructions are put in one system
// message at the start, because some chat templates take no other role and
// no second system message.
func TestInstructionsAreOneSystemMessageAtTheStart(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	_, err := m.HandleRequest(context.Background(), model.NewRequest(
		model.NewIdentityPart("You are Ada."),
		model.NewSystemInstructionsPart("rules", "Be brief."),
		model.NewTaskInstructionsPart("Add the numbers."),
		model.NewUserMessagePart(serializable.VString("hi"))))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v, want a system message and then the user's", body.Messages)
	}
	system, _ := body.Messages[0].Content.(string)
	for _, want := range []string{"You are Ada.", "<rules>Be brief.</rules>", "Add the numbers."} {
		if !strings.Contains(system, want) {
			t.Errorf("system message %q lacks %q", system, want)
		}
	}
}
