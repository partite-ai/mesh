package bedrock

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream/eventstreamapi"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

// claudeStream is one short answer, in invoke-with-response-stream order.
var claudeStream = []string{
	`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude","content":[],"stop_reason":null,"usage":{"input_tokens":12,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":2}}`,
	`{"type":"message_stop","amazon-bedrock-invocationMetrics":{"inputTokenCount":12,"outputTokenCount":2,"invocationLatency":100,"firstByteLatency":50}}`,
}

// writeClaudeStream writes claudeStream in AWS event-stream framing. Each
// frame is a "chunk" event whose payload holds one Anthropic event in base64.
func writeClaudeStream(t *testing.T, w http.ResponseWriter) {
	writeClaudeEvents(t, w, claudeStream, "")
}

// writeClaudeEvents writes events in AWS event-stream framing. If exception
// is not empty, an exception frame of that type follows the events, as
// bedrock-runtime sends when the model fails during an answer.
func writeClaudeEvents(t *testing.T, w http.ResponseWriter, events []string, exception string) {
	w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
	var frames bytes.Buffer
	for _, event := range events {
		payload, err := json.Marshal(map[string]string{"bytes": base64.StdEncoding.EncodeToString([]byte(event))})
		if err != nil {
			t.Error(err)
			return
		}
		msg := eventstream.Message{Payload: payload}
		msg.Headers.Set(eventstreamapi.MessageTypeHeader, eventstream.StringValue(eventstreamapi.EventMessageType))
		msg.Headers.Set(eventstreamapi.EventTypeHeader, eventstream.StringValue("chunk"))
		if err := eventstream.NewEncoder().Encode(&frames, msg); err != nil {
			t.Error(err)
			return
		}
	}
	if exception != "" {
		msg := eventstream.Message{Payload: []byte(`{"message":"the model failed"}`)}
		msg.Headers.Set(eventstreamapi.MessageTypeHeader, eventstream.StringValue(eventstreamapi.ExceptionMessageType))
		msg.Headers.Set(eventstreamapi.ExceptionTypeHeader, eventstream.StringValue(exception))
		if err := eventstream.NewEncoder().Encode(&frames, msg); err != nil {
			t.Error(err)
			return
		}
	}
	w.Write(frames.Bytes())
}

type runtimeRequest struct {
	escapedPath string
	header      http.Header
	body        map[string]any
}

// claudeServer serves the control plane and a Claude stream.
func claudeServer(t *testing.T) (bedrockProvider, *runtimeRequest) {
	t.Helper()
	seen := &runtimeRequest{}
	p, _ := controlPlane(t, nil, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen.escapedPath = r.URL.EscapedPath()
		seen.header = r.Header.Clone()
		seen.body = nil
		if err := json.Unmarshal(raw, &seen.body); err != nil {
			t.Error(err)
		}
		writeClaudeStream(t, w)
	})
	return p, seen
}

type toolPart string

func (p toolPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	enc.EncodeToolDefinition(string(p), "the "+string(p)+" tool", nil)
}

func TestAClaudeRequestUsesTheInvokeStreamPath(t *testing.T) {
	p, seen := claudeServer(t)
	m := newTestModel(t, p, &model.ProfileConfig{Model: "us.anthropic.claude-opus-5-5", MaxTokens: optional.Of(16)}, model.ModelOptions{})
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(hello())); err != nil {
		t.Fatal(err)
	}
	if want := "/model/us.anthropic.claude-opus-5-5/invoke-with-response-stream"; seen.escapedPath != want {
		t.Errorf("path = %q, want %q", seen.escapedPath, want)
	}
	if got := seen.body["anthropic_version"]; got != "bedrock-2023-05-31" {
		t.Errorf("anthropic_version = %v, want bedrock-2023-05-31", got)
	}
}

// A tool defined after the user message adds a tool between turns. Only a model
// that takes tool changes sends the inline-tools beta.
func TestTheAnthropicModelIDDecidesTheToolChangeBeta(t *testing.T) {
	for _, tc := range []struct {
		id       string
		wantBeta bool
	}{
		{"us.anthropic.claude-opus-5-5", true},
		{"us.anthropic.claude-sonnet-4-6", false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p, seen := claudeServer(t)
			m := newTestModel(t, p, &model.ProfileConfig{Model: tc.id, MaxTokens: optional.Of(16)}, model.ModelOptions{})
			if _, err := m.HandleRequest(context.Background(), model.NewRequest(toolPart("resize"), hello(), toolPart("crop"))); err != nil {
				t.Fatal(err)
			}
			betas, _ := seen.body["anthropic_beta"].([]any)
			if got := slices.Contains(betas, any("inline-tools-2026-09-15")); got != tc.wantBeta {
				t.Errorf("anthropic_beta = %v, want inline-tools-2026-09-15 present = %v", seen.body["anthropic_beta"], tc.wantBeta)
			}
			if got := seen.header.Values("anthropic-beta"); len(got) != 0 {
				t.Errorf("anthropic-beta header = %q, want none", got)
			}
		})
	}
}

func TestAClaudeApplicationProfileIsSentByEscapedARNAndPricedByTheBaseModel(t *testing.T) {
	p, seen := claudeServer(t)
	recorder := &pricingRecorder{UsageRecorder: &modeltest.UsageRecorder{}}
	m := newTestModel(t, p, &model.ProfileConfig{Model: claudeProfileARN, MaxTokens: optional.Of(16)}, model.ModelOptions{ProviderType: model.ProviderTypeBedrock, CostProvider: recorder})
	ctx := recorder.Context(t.Context())
	if _, err := m.HandleRequest(ctx, model.NewRequest(hello())); err != nil {
		t.Fatal(err)
	}
	trace.AgentError(ctx, nil, nil)
	record := recorder.LastModelTrace()
	if want := url.QueryEscape(claudeProfileARN); !strings.Contains(seen.escapedPath, want) {
		t.Errorf("path = %q, want it to contain %q", seen.escapedPath, want)
	}
	if record == nil {
		t.Fatal("no usage record")
	}
	var metadata model.ResponseMetadata
	if err := json.Unmarshal(record.Metadata.Value(), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.RequestedModel != claudeProfileARN {
		t.Errorf("RequestedModel = %q, want %q", metadata.RequestedModel, claudeProfileARN)
	}
	if want := "global.anthropic.claude-opus-4-6-v1"; recorder.pricedModel != want {
		t.Errorf("priced model = %q, want %q", recorder.pricedModel, want)
	}
}

// A transient exception in the stream is a rate limit or a provider error, so
// the caller can try again. Any other exception keeps its plain error.
func TestAnExceptionInTheClaudeStreamIsTransient(t *testing.T) {
	for _, tc := range []struct {
		exception string
		want      string
	}{
		{"throttlingException", "rate limit"},
		{"serviceUnavailableException", "provider"},
		{"internalServerException", "provider"},
		{"modelStreamErrorException", "provider"},
		{"modelTimeoutException", "provider"},
		{"validationException", "plain"},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeClaudeEvents(t, w, claudeStream[:3], tc.exception)
		}))
		p := bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
		m := newTestModel(t, p, &model.ProfileConfig{Model: "us.anthropic.claude-sonnet-4-6", MaxTokens: optional.Of(16)}, model.ModelOptions{})
		_, err := m.HandleRequest(context.Background(), model.NewRequest(hello()))
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.exception) {
			t.Errorf("%s: got %v, want an error that names the exception", tc.exception, err)
			continue
		}
		var rateLimit *model.RateLimitError
		var providerErr *model.ProviderError
		got := "plain"
		switch {
		case errors.As(err, &rateLimit):
			got = "rate limit"
		case errors.As(err, &providerErr):
			got = "provider"
		}
		if got != tc.want {
			t.Errorf("%s: got a %s error (%v), want a %s error", tc.exception, got, err, tc.want)
		}
	}
}

// Amazon Bedrock rejects a top-level cache_control next to an output format.
func TestTheTopLevelCacheControlIsSentOnlyWithoutAnOutputSchema(t *testing.T) {
	for _, tc := range []struct {
		name   string
		schema model.ToolSchema
	}{
		{"no output schema", nil},
		{"output schema", citySchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, seen := claudeServer(t)
			m := newTestModel(t, p, &model.ProfileConfig{Model: "us.anthropic.claude-sonnet-4-6", MaxTokens: optional.Of(16)}, model.ModelOptions{})
			// The answer is not JSON, so HandleRequest fails with a schema; only the request matters.
			m.HandleRequest(context.Background(), &model.Request{
				Parts:        []model.MessagePart{model.NewIdentityPart("You are helpful."), hello()},
				OutputSchema: tc.schema,
			})
			if seen.body == nil {
				t.Fatal("the server saw no request")
			}
			if _, ok := seen.body["cache_control"]; ok != (tc.schema == nil) {
				t.Errorf("cache_control = %v, with an output schema = %v", seen.body["cache_control"], tc.schema != nil)
			}
			outputConfig, _ := seen.body["output_config"].(map[string]any)
			if _, ok := outputConfig["format"]; ok != (tc.schema != nil) {
				t.Errorf("output_config = %v, with an output schema = %v", seen.body["output_config"], tc.schema != nil)
			}
			system, _ := seen.body["system"].([]any)
			if len(system) == 0 || system[len(system)-1].(map[string]any)["cache_control"] == nil {
				t.Errorf("system = %v, want a breakpoint on the last block", seen.body["system"])
			}
		})
	}
}
