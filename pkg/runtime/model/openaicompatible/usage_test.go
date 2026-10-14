package openaicompatible

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	openaisdk "github.com/openai/openai-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func chatUsage(t *testing.T, usage string) *openaisdk.ChatCompletion {
	t.Helper()
	var response openaisdk.ChatCompletion
	raw := `{"id":"c1","model":"returned","system_fingerprint":"fp","service_tier":"default","time_info":{"queue_time":0.01},"secret":"do-not-copy","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"secret-content"}}],"usage":` + usage + `}`
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	return &response
}
func checkCount(t *testing.T, got *int64, want int64) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("got %v, want %d", got, want)
	}
}
func TestCompatibleUsageVendorExtensions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		typ      model.ProviderType
		details  string
		want     *int64
		conflict bool
	}{
		{"generic_ignores_vendor", model.ProviderTypeOpenAICompatible, `"output_tokens_details":{"reasoning_tokens":10}`, nil, false},
		{"fireworks_fallback", model.ProviderTypeFireworks, `"output_tokens_details":{"reasoning_tokens":10}`, new(int64(10)), false},
		{"fireworks_primary", model.ProviderTypeFireworks, `"completion_tokens_details":{"reasoning_tokens":10}`, new(int64(10)), false},
		{"fireworks_agree", model.ProviderTypeFireworks, `"completion_tokens_details":{"reasoning_tokens":10},"output_tokens_details":{"reasoning_tokens":10}`, new(int64(10)), false},
		{"fireworks_conflict", model.ProviderTypeFireworks, `"completion_tokens_details":{"reasoning_tokens":10},"output_tokens_details":{"reasoning_tokens":11}`, nil, true},
		{"cerebras", model.ProviderTypeCerebras, `"completion_tokens_details":{"reasoning_tokens":10}`, new(int64(10)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"prompt_tokens":160,"completion_tokens":30,"total_tokens":190,"prompt_tokens_details":{"cached_tokens":40},"vendor_extra":123,` + tc.details + `}`
			got := normalizeUsage(chatUsage(t, raw), "requested", tc.typ, true)
			checkCount(t, got.Usage.InputTokens, 160)
			checkCount(t, got.Usage.OutputTokens, 30)
			checkCount(t, got.Usage.TotalTokens, 190)
			checkCount(t, got.Usage.UncachedInputTokens, 120)
			if tc.want == nil {
				if got.Usage.ReasoningTokens != nil {
					t.Fatal("vendor-only/conflicting count used")
				}
			} else {
				checkCount(t, got.Usage.ReasoningTokens, *tc.want)
			}
			if tc.conflict && !slices.Contains(got.Metadata.Diagnostics, "reasoning_count_conflict") {
				t.Fatal("conflict not reported")
			}
			if string(got.RawUsage) != raw || got.Metadata.SystemFingerprint != "fp" || got.Metadata.ResponseID != "c1" || got.ModelName != "returned" {
				t.Fatalf("metadata/raw lost: %#v", got)
			}
			if strings.Contains(string(got.Metadata.ProviderMetadata), "secret") {
				t.Fatal("content leaked")
			}
			if tc.typ == model.ProviderTypeCerebras && !strings.Contains(string(got.Metadata.ProviderMetadata), "queue_time") {
				t.Fatal("Cerebras timing lost")
			}
		})
	}
}
func TestCompatibleUsagePresenceAndSubsets(t *testing.T) {
	raw := `{"prompt_tokens":160,"completion_tokens":30,"prompt_tokens_details":{"cached_tokens":40,"audio_tokens":5},"completion_tokens_details":{"reasoning_tokens":10,"audio_tokens":2,"accepted_prediction_tokens":3,"rejected_prediction_tokens":4}}`
	got := normalizeUsage(chatUsage(t, raw), "m", model.ProviderTypeOpenAICompatible, true)
	checkCount(t, got.Usage.TotalTokens, 190)
	checkCount(t, got.Usage.InputAudioTokens, 5)
	checkCount(t, got.Usage.OutputAudioTokens, 2)
	checkCount(t, got.Usage.AcceptedPredictionTokens, 3)
	checkCount(t, got.Usage.RejectedPredictionTokens, 4)
	if got.Usage.CacheWriteTokens != nil {
		t.Fatal("write count invented")
	}
	zero := normalizeUsage(chatUsage(t, `{"prompt_tokens":0,"completion_tokens":0}`), "m", model.ProviderTypeCerebras, true)
	checkCount(t, zero.Usage.TotalTokens, 0)
	if zero.Usage.CacheReadTokens != nil || zero.Usage.ReasoningTokens != nil {
		t.Fatal("missing subsets became zero")
	}
	unknown := normalizeUsage(chatUsage(t, `null`), "m", model.ProviderTypeCerebras, true)
	if unknown.Usage.TotalTokens != nil || unknown.Metadata.UsageComplete {
		t.Fatal("no usage became complete zero")
	}
}
