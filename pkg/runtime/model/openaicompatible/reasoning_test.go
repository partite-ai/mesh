package openaicompatible

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// Fireworks writes reasoning_content and Cerebras writes reasoning. The part
// records which member came in and sends it back under the same member.
func TestReasoningRoundTripsBesideAToolCall(t *testing.T) {
	for _, field := range []string{"reasoning_content", "reasoning"} {
		t.Run(field, func(t *testing.T) {
			var bodies []map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				bodies = append(bodies, body)
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"","` + field + `":"I should call f","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{\"q\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
			}))
			defer srv.Close()
			m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})

			parts, err := m.HandleRequest(context.Background(), model.NewRequest())
			if err != nil {
				t.Fatal(err)
			}
			if len(parts) != 2 {
				t.Fatalf("got %d parts: %#v", len(parts), parts)
			}
			thinking, ok := parts[0].(model.ModelResponsePartThinking)
			if !ok || thinking.GetThoughts() != "I should call f" {
				t.Fatalf("first part is %#v", parts[0])
			}
			call, ok := parts[1].(model.ModelResponsePartToolUse)
			if !ok || call.GetToolCallID() != "c1" {
				t.Fatalf("second part is %#v", parts[1])
			}

			// The agent stores parts between turns. The stored form must keep
			// the member name, or the replay would use the wrong one.
			stored, err := modelResponseThinkingSerde{}.Encode(parts[0].(modelResponseThinking))
			if err != nil {
				t.Fatal(err)
			}
			restored, err := modelResponseThinkingSerde{}.Decode(stored)
			if err != nil {
				t.Fatal(err)
			}
			if restored.field != field || restored.text != "I should call f" {
				t.Fatalf("restored %+v", restored)
			}

			next := model.NewRequest(restored, parts[1],
				model.NewToolOutputPart("c1", []serializable.Value{serializable.VString("done")}, false))
			if _, err := m.HandleRequest(context.Background(), next); err != nil {
				t.Fatal(err)
			}
			messages, _ := bodies[1]["messages"].([]any)
			var assistant map[string]any
			for _, msg := range messages {
				msg, _ := msg.(map[string]any)
				if msg["role"] == "assistant" {
					assistant = msg
					break
				}
			}
			if assistant == nil {
				t.Fatalf("no assistant message in %v", messages)
			}
			if assistant[field] != "I should call f" {
				t.Fatalf("assistant message lacks %s: %v", field, assistant)
			}
			if calls, _ := assistant["tool_calls"].([]any); len(calls) != 1 {
				t.Fatalf("assistant message lacks the tool call: %v", assistant)
			}
		})
	}
}

func TestAnAnswerWithoutReasoningHasNoThinkingPart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi","reasoning_content":null},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	parts, err := m.HandleRequest(context.Background(), model.NewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("got %d parts", len(parts))
	}
	if _, ok := parts[0].(model.ModelResponsePartThinking); ok {
		t.Fatal("null reasoning became a thinking part")
	}
}
