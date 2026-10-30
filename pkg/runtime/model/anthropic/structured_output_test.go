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
)

// answerStream is a reply that thinks, then answers in JSON text.
const answerStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"{\"city\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"\"Paris\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}

`

type citySchema struct{}

func (citySchema) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"city": map[string]any{"type": "string"}},
		"required":             []any{"city"},
		"additionalProperties": false,
	}
}

// answerModel returns a model that answers with answerStream. The body keeps
// the last request body.
func answerModel(body *[]byte) model.Model {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		*body, _ = io.ReadAll(r.Body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(answerStream)),
			Request:    r,
		}, nil
	})}
	return newModel(&ModelProviderConfig{ApiKey: "k"},
		&model.ProfileConfig{Model: "claude-opus-5-5", MaxTokens: optional.Of(16)},
		model.ModelOptions{},
		option.WithHTTPClient(client), option.WithBaseURL("http://anthropic.test"))
}

// A request with an output schema sends it as the output format, keeps the
// tools and thinking, forces no tool, and reads the answer from the text.
func TestOutputSchemaIsTheOutputFormat(t *testing.T) {
	var body []byte
	m := answerModel(&body)

	parts, err := m.HandleRequest(context.Background(), &model.Request{
		Parts:        []model.MessagePart{toolPart("lookup"), model.NewUserMessagePart(serializable.VString("where?"))},
		OutputSchema: citySchema{},
	})
	if err != nil {
		t.Fatal(err)
	}

	var sent struct {
		ToolChoice   json.RawMessage         `json:"tool_choice"`
		Tools        []struct{ Name string } `json:"tools"`
		OutputConfig struct {
			Effort string `json:"effort"`
			Format struct {
				Type   string         `json:"type"`
				Schema map[string]any `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.ToolChoice != nil {
		t.Errorf("tool_choice = %s, want none", sent.ToolChoice)
	}
	if len(sent.Tools) != 1 || sent.Tools[0].Name != "lookup" {
		t.Errorf("tools = %+v, want lookup", sent.Tools)
	}
	if sent.OutputConfig.Effort != "" {
		t.Errorf("effort = %q, want none for a profile that sets none", sent.OutputConfig.Effort)
	}
	if sent.OutputConfig.Format.Type != "json_schema" || sent.OutputConfig.Format.Schema["type"] != "object" {
		t.Errorf("output_config.format = %+v, want the schema", sent.OutputConfig.Format)
	}

	if len(parts) != 1 {
		t.Fatalf("parts = %v, want one", parts)
	}
	structured, ok := parts[0].(model.ModelResponsePartStructured)
	if !ok {
		t.Fatalf("part = %T, want a structured part", parts[0])
	}
	answer, _ := structured.GetStructuredOutput().(serializable.VMap)
	if city, _ := answer.Get("city"); city != serializable.VString("Paris") {
		t.Errorf("answer = %v, want city Paris", structured.GetStructuredOutput())
	}
}

// A reply that calls a tool comes back as tool calls, not as an answer.
func TestOutputSchemaReplyCanCallATool(t *testing.T) {
	var betas []string
	parts, err := stubModel(&betas).HandleRequest(context.Background(), &model.Request{
		Parts:        []model.MessagePart{toolPart("lookup"), model.NewUserMessagePart(serializable.VString("where?"))},
		OutputSchema: citySchema{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	for _, part := range parts {
		if _, ok := part.(model.ModelResponsePartStructured); ok {
			t.Errorf("reply holds a structured part: %v", parts)
		}
		if _, ok := part.(model.ModelResponsePartToolUse); ok {
			calls++
		}
	}
	if calls != 1 {
		t.Errorf("parts = %v, want one tool call", parts)
	}
}

// A request with an output schema keeps the top-level cache_control.
func TestOutputSchemaKeepsTheTopLevelCacheControl(t *testing.T) {
	var body []byte
	m := answerModel(&body)

	_, err := m.HandleRequest(context.Background(), &model.Request{
		Parts:        []model.MessagePart{model.NewUserMessagePart(serializable.VString("where?"))},
		OutputSchema: citySchema{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		CacheControl json.RawMessage `json:"cache_control"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	if string(sent.CacheControl) != `{"type":"ephemeral"}` {
		t.Errorf("cache_control = %s, want ephemeral", sent.CacheControl)
	}
}
