package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// progressUpdateStream is a reply under display "updates": an empty
// reasoning block, a progress update, then a tool call.
const progressUpdateStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-reasoning"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"Found the config. Checking the logs next."}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig-update"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: content_block_start
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}}

event: content_block_stop
data: {"type":"content_block_stop","index":2}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

func replyUnder(t *testing.T, edit func(*model.ProfileConfig)) []model.ModelResponsePart {
	t.Helper()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(progressUpdateStream)),
			Request:    r,
		}, nil
	})}
	conf := &model.ProfileConfig{Model: "claude-opus-5-5", MaxTokens: optional.Of(16)}
	edit(conf)
	m := newModel(&ModelProviderConfig{ApiKey: "k"}, conf, model.ModelOptions{},
		option.WithHTTPClient(client), option.WithBaseURL("http://anthropic.test"))
	parts, err := m.HandleRequest(context.Background(),
		model.NewRequest(toolPart("lookup"), model.NewUserMessagePart(serializable.VString("go"))))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 {
		t.Fatalf("parts = %v, want three", parts)
	}
	return parts
}

// Under display "updates", a thinking block with text is a progress update
// and reads as a message. An empty one stays thinking.
func TestProgressUpdatesReadAsMessagesUnderUpdates(t *testing.T) {
	parts := replyUnder(t, func(c *model.ProfileConfig) {
		c.ThinkingDisplay = optional.Of(thinkingDisplayUpdates)
	})
	if _, ok := parts[0].(model.ModelResponsePartThinking); !ok {
		t.Errorf("part 0 = %T, want thinking", parts[0])
	}
	update, ok := parts[1].(model.ModelResponsePartText)
	if !ok {
		t.Fatalf("part 1 = %T, want text", parts[1])
	}
	if update.GetText() != "Found the config. Checking the logs next." {
		t.Errorf("text = %q", update.GetText())
	}
	if _, ok := parts[1].(model.ModelResponsePartThinking); ok {
		t.Error("the progress update also reads as thinking")
	}

	// It goes back to the model as the thinking block it was, and survives
	// the conversation store.
	stored, err := serde.Encode(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	restored, err := serde.Decode[model.ModelResponsePart](stored)
	if err != nil {
		t.Fatal(err)
	}
	sent, _ := encodeRequest(t, true, model.NewUserMessagePart(serializable.VString("go")), restored)
	var block map[string]any
	if err := json.Unmarshal(sent.Messages[1].Content[0], &block); err != nil {
		t.Fatal(err)
	}
	if block["type"] != "thinking" || block["signature"] != "sig-update" || block["thinking"] != "Found the config. Checking the logs next." {
		t.Errorf("block sent back = %v, want the thinking block unchanged", block)
	}
}

// Under display "summarized" every thinking block stays thinking.
func TestThinkingStaysThinkingUnderSummarized(t *testing.T) {
	parts := replyUnder(t, func(c *model.ProfileConfig) {
		c.ThinkingDisplay = optional.Of(thinkingDisplaySummarized)
	})
	for _, part := range parts[:2] {
		if _, ok := part.(model.ModelResponsePartThinking); !ok {
			t.Errorf("part = %T, want thinking", part)
		}
	}
}
