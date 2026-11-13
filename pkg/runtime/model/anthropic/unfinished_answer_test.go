package anthropic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// unfinishedStream is a stream of one content block that stops for
// stopReason.
func unfinishedStream(block, delta, stopReason string) string {
	return "event: message_start\ndata: " + `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n" +
		"event: content_block_start\ndata: " + fmt.Sprintf(`{"type":"content_block_start","index":0,"content_block":%s}`, block) + "\n\n" +
		"event: content_block_delta\ndata: " + fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":%s}`, delta) + "\n\n" +
		"event: content_block_stop\ndata: " + `{"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\ndata: " + fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q,"stop_sequence":null},"usage":{"output_tokens":16}}`, stopReason) + "\n\n" +
		"event: message_stop\ndata: " + `{"type":"message_stop"}` + "\n\n"
}

// An answer the model did not finish is an error whatever it holds, with or
// without an output schema, so a tool call cut short is never run with the
// arguments it lost, and cut text is never taken as the answer. Only the token
// limit wraps ErrOutputTokenLimit. None is a ProviderError, because asking
// again gets the same answer.
func TestAnUnfinishedAnswerIsAnError(t *testing.T) {
	blocks := map[string][2]string{
		"text":     {`{"type":"text","text":""}`, `{"type":"text_delta","text":"It is in Pa"}`},
		"tool use": {`{"type":"tool_use","id":"t1","name":"lookup","input":{}}`, `{"type":"input_json_delta","partial_json":"{\"query\":\"Pa"}`},
	}
	stops := []struct {
		reason     string
		tokenLimit bool
	}{
		{"max_tokens", true},
		{"refusal", false},
		{"model_context_window_exceeded", false},
	}
	for name, block := range blocks {
		for _, stop := range stops {
			for _, schema := range []model.ToolSchema{nil, citySchema{}} {
				t.Run(name+"/"+stop.reason+"/"+strconv.FormatBool(schema != nil), func(t *testing.T) {
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, unfinishedStream(block[0], block[1], stop.reason))
					}))
					defer srv.Close()
					m := newModel("k", &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(16)}, model.ModelOptions{}, option.WithBaseURL(srv.URL), option.WithMaxRetries(0))

					parts, err := m.HandleRequest(context.Background(), &model.Request{
						Parts:        []model.MessagePart{model.NewUserMessagePart(serializable.VString("where?"))},
						OutputSchema: schema,
					})
					var providerErr *model.ProviderError
					if err == nil || parts != nil || errors.As(err, &providerErr) || errors.Is(err, model.ErrOutputTokenLimit) != stop.tokenLimit {
						t.Fatalf("got %#v, %v (%T), want a plain error, token limit = %v", parts, err, err, stop.tokenLimit)
					}
					if !strings.Contains(err.Error(), stop.reason) {
						t.Errorf("error %q does not name the stop reason", err)
					}
				})
			}
		}
	}
}
