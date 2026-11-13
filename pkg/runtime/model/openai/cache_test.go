package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go/option"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type toolPart string

func (p toolPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	enc.EncodeToolDefinition(string(p), "the "+string(p)+" tool", nil)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// sentBody sends a prompt to a model of an ID and returns the request body.
func sentBody(t *testing.T, modelID string, parts ...model.MessagePart) map[string]json.RawMessage {
	t.Helper()
	var body []byte
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, _ = io.ReadAll(r.Body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(toolCallResponse)),
			Request:    r,
		}, nil
	})}
	m := newModel(&model.ProfileConfig{Model: modelID},
		model.ModelOptions{},
		option.WithAPIKey("k"), option.WithHTTPClient(client), option.WithBaseURL("http://openai.test"))
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(parts...)); err != nil {
		t.Fatal(err)
	}
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	return sent
}

func cachePrompt(instructions string) []model.MessagePart {
	return []model.MessagePart{
		toolPart("search"),
		model.NewIdentityPart("You are helpful."),
		model.NewTaskInstructionsPart(instructions),
		model.NewUserMessagePart(serializable.VString("hello")),
	}
}

// From GPT-5.6, the developer instructions end in an explicit breakpoint, and
// the model places the one at the latest message itself.
func TestDeveloperInstructionsEndInACacheBreakpoint(t *testing.T) {
	sent := sentBody(t, "gpt-5.6", cachePrompt("Help.")...)
	var input []json.RawMessage
	if err := json.Unmarshal(sent["input"], &input); err != nil {
		t.Fatal(err)
	}
	if len(input) != 3 {
		t.Fatalf("input = %s", sent["input"])
	}
	if !strings.Contains(string(input[1]), `"prompt_cache_breakpoint":{"mode":"explicit"}`) {
		t.Errorf("the last developer message has no breakpoint: %s", input[1])
	}
	if strings.Contains(string(input[0]), "prompt_cache_breakpoint") || strings.Contains(string(input[2]), "prompt_cache_breakpoint") {
		t.Errorf("a breakpoint is somewhere else: %s", sent["input"])
	}
	if _, ok := sent["prompt_cache_key"]; ok {
		t.Error("a model that takes breakpoints was sent a prompt_cache_key")
	}
}

// Before GPT-5.6, there are no breakpoints, and the prompt_cache_key names the
// shared prefix: the same for the same tools and instructions.
func TestOlderModelsGetAPromptCacheKey(t *testing.T) {
	first := sentBody(t, "gpt-5.5", cachePrompt("Help.")...)
	if strings.Contains(string(first["input"]), "prompt_cache_breakpoint") {
		t.Errorf("an older model was sent a breakpoint: %s", first["input"])
	}
	again := sentBody(t, "gpt-5.5", append(cachePrompt("Help."), model.NewUserMessagePart(serializable.VString("more")))...)
	other := sentBody(t, "gpt-5.5", cachePrompt("Help differently.")...)
	if len(first["prompt_cache_key"]) == 0 || string(first["prompt_cache_key"]) != string(again["prompt_cache_key"]) {
		t.Errorf("keys %s and %s differ for one prefix", first["prompt_cache_key"], again["prompt_cache_key"])
	}
	if string(first["prompt_cache_key"]) == string(other["prompt_cache_key"]) {
		t.Error("two prefixes share a key")
	}
}

func TestTakesCacheBreakpoints(t *testing.T) {
	for modelID, want := range map[string]bool{
		"gpt-5.6":      true,
		"gpt-5.6-mini": true,
		"gpt-6.1-sol":  true,
		"gpt-5.5":      false,
		"gpt-5":        false,
		"gpt-5-mini":   false,
		"gpt-4.1":      false,
		"o3":           false,

		// A fine-tuned model caches like the model it was tuned from.
		"ft:gpt-4o-2024-08-06:acme::Ab12":               false,
		"ft:o4-mini-2025-04-16:acme::Ef56:ckpt-step-88": false,
		"ft:gpt-5.6-2026-10-01:acme:support:Cd34":       true,
	} {
		if got := takesCacheBreakpoints(modelID); got != want {
			t.Errorf("takesCacheBreakpoints(%q) = %v, want %v", modelID, got, want)
		}
	}
}
