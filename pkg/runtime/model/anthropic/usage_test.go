package anthropic

import (
	"encoding/json"
	"slices"
	"testing"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func usageMessage(t *testing.T, usage string) *anthropicsdk.Message {
	t.Helper()
	var message anthropicsdk.Message
	if err := json.Unmarshal([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"returned","content":[],"stop_reason":"end_turn","usage":`+usage+`}`), &message); err != nil {
		t.Fatal(err)
	}
	return &message
}
func wantTokens(t *testing.T, value *int64, want int64) {
	t.Helper()
	if value == nil || *value != want {
		t.Fatalf("got %v, want %d", value, want)
	}
}

func TestAnthropicUsageInclusive(t *testing.T) {
	raw := `{"input_tokens":100,"cache_read_input_tokens":40,"cache_creation_input_tokens":20,"output_tokens":30,"output_tokens_details":{"thinking_tokens":10},"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":0},"service_tier":"standard","inference_geo":"us","vendor_extra":{"x":1}}`
	got := normalizeUsage(usageMessage(t, raw), "requested", false, true)
	wantTokens(t, got.Usage.InputTokens, 160)
	wantTokens(t, got.Usage.OutputTokens, 30)
	wantTokens(t, got.Usage.TotalTokens, 190)
	wantTokens(t, got.Usage.UncachedInputTokens, 100)
	wantTokens(t, got.Usage.ReasoningTokens, 10)
	if string(got.RawUsage) != raw {
		t.Fatalf("raw evidence lost: %s", got.RawUsage)
	}
	if got.ModelName != "returned" || got.Metadata.ResponseID != "msg_1" || got.Metadata.RequestedModel != "requested" || got.Metadata.InferenceRegion != "us" || got.Metadata.ServiceTier != "standard" || !got.Metadata.UsageComplete {
		t.Fatalf("metadata lost: %#v", got.Metadata)
	}
}

func TestAnthropicUsagePresence(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		known     bool
	}{
		{"zero", `{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":0}`, true},
		{"missing", `{"input_tokens":0,"output_tokens":0}`, false},
		{"null", `null`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeUsage(usageMessage(t, tc.raw), "m", false, true)
			if tc.known {
				wantTokens(t, got.Usage.InputTokens, 0)
				wantTokens(t, got.Usage.TotalTokens, 0)
			} else if got.Usage.InputTokens != nil || got.Usage.CacheReadTokens != nil || got.Usage.CacheWriteTokens != nil || got.Usage.TotalTokens != nil {
				t.Fatal("missing counter became zero")
			}
		})
	}
	got := normalizeUsage(nil, "m", false, false)
	if got.ModelName != "m" || got.Usage.InputTokens != nil || got.Metadata.UsageComplete {
		t.Fatal("missing response invented evidence")
	}
	n := normalizeUsage(usageMessage(t, `{"input_tokens":-1,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":1}`), "m", false, true)
	if n.Usage.UncachedInputTokens != nil || !slices.Contains(n.Metadata.Diagnostics, "invalid_token_count:input_tokens") {
		t.Fatal("negative count accepted")
	}
	big := normalizeUsage(usageMessage(t, `{"input_tokens":9223372036854775807,"cache_read_input_tokens":1,"cache_creation_input_tokens":1,"output_tokens":1}`), "m", false, true)
	if big.Usage.InputTokens != nil || big.Usage.TotalTokens != nil || !slices.Contains(big.Metadata.Diagnostics, "token_range_exceeded:input_tokens") {
		t.Fatal("overflow wrapped")
	}
}

func TestAnthropicUsageStreamMerge(t *testing.T) {
	var message anthropicsdk.Message
	events := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"returned","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":100,"cache_read_input_tokens":40,"cache_creation_input_tokens":20,"output_tokens":1}}}`,
		`{"type":"message_delta","delta":{"stop_reason":null},"usage":{"output_tokens":20}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":30,"output_tokens_details":{"thinking_tokens":10},"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":0}}}`,
		`{"type":"message_stop"}`,
	}
	for _, raw := range events {
		var e anthropicsdk.MessageStreamEventUnion
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(err)
		}
		if err := message.Accumulate(e); err != nil {
			t.Fatal(err)
		}
	}
	got := normalizeUsage(&message, "requested", false, true)
	wantTokens(t, got.Usage.OutputTokens, 30)
	wantTokens(t, got.Usage.TotalTokens, 190)
	wantTokens(t, got.Usage.ReasoningTokens, 10)
	wantTokens(t, got.Usage.CacheWrite5mTokens, 20)
	partial := normalizeUsage(&message, "requested", false, false)
	if partial.Metadata.UsageComplete || partial.Usage.OutputTokens != nil || partial.Usage.ReasoningTokens != nil || partial.Usage.TotalTokens != nil {
		t.Fatal("unfinished stream billed as final")
	}
	wantTokens(t, partial.Usage.InputTokens, 160)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(partial.RawUsage, &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["output_tokens"]) != "30" {
		t.Fatal("partial raw observations lost")
	}
}

func TestAnthropicUsageTTL(t *testing.T) {
	base := `{"input_tokens":100,"cache_read_input_tokens":40,"cache_creation_input_tokens":20,"output_tokens":30}`
	got := normalizeUsage(usageMessage(t, base), "m", false, true)
	if got.Usage.CacheWrite5mTokens != nil || got.Usage.CacheWrite1hTokens != nil {
		t.Fatal("unknown TTL invented")
	}
	got = normalizeUsage(usageMessage(t, base), "m", true, true)
	wantTokens(t, got.Usage.CacheWrite5mTokens, 20)
	wantTokens(t, got.Usage.CacheWrite1hTokens, 0)
	if !slices.Contains(got.Metadata.Diagnostics, "anthropic_5m_cache_request_default") {
		t.Fatal("request derivation not recorded")
	}
	got = normalizeUsage(usageMessage(t, `{"input_tokens":100,"cache_read_input_tokens":40,"cache_creation_input_tokens":20,"output_tokens":30,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":20}}`), "m", true, true)
	wantTokens(t, got.Usage.CacheWrite1hTokens, 20)
	wantTokens(t, got.Usage.CacheWrite5mTokens, 0)
	// Helper output must also survive the shared validation unchanged.
	got = model.CompleteModelUsage(t.Context(), model.ModelOptions{}, got)
	wantTokens(t, got.Usage.TotalTokens, 190)
}
