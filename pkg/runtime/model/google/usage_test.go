package google

import (
	"encoding/json"
	"slices"
	"testing"

	"google.golang.org/genai"
)

func geminiCount(t *testing.T, got *int64, want int64) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("got %v, want %d", got, want)
	}
}
func TestGeminiUsageInclusive(t *testing.T) {
	raw := json.RawMessage(`{"promptTokenCount":160,"candidatesTokenCount":20,"thoughtsTokenCount":10,"totalTokenCount":193,"cachedContentTokenCount":40,"toolUsePromptTokenCount":3,"trafficType":"ON_DEMAND","promptTokensDetails":[{"modality":"TEXT","tokenCount":150},{"modality":"AUDIO","tokenCount":10}],"cacheTokensDetails":[{"modality":"TEXT","tokenCount":40}]}`)
	response := &genai.GenerateContentResponse{ModelVersion: "returned", ResponseID: "g1"}
	got := normalizeUsage(response, "requested", &usageCapture{RawUsage: raw, Complete: true})
	geminiCount(t, got.Usage.InputTokens, 160)
	geminiCount(t, got.Usage.OutputTokens, 30)
	geminiCount(t, got.Usage.TotalTokens, 190)
	geminiCount(t, got.Usage.ProviderTotalTokens, 193)
	geminiCount(t, got.Usage.UncachedInputTokens, 120)
	geminiCount(t, got.Usage.InputAudioTokens, 10)
	geminiCount(t, got.Usage.ToolPromptTokens, 3)
	if got.Usage.CacheWriteTokens != nil || got.ModelName != "returned" || got.Metadata.ResponseID != "g1" || got.Metadata.TrafficType != "ON_DEMAND" || len(got.Usage.ModalityTokens) != 2 || !slices.Contains(got.Metadata.Diagnostics, "provider_total_mismatch") {
		t.Fatalf("usage metadata lost: %#v", got)
	}
}
func TestGeminiUsagePresence(t *testing.T) {
	got := normalizeUsage(&genai.GenerateContentResponse{}, "m", &usageCapture{Complete: true, RawUsage: json.RawMessage(`{"promptTokenCount":0,"candidatesTokenCount":0}`)})
	geminiCount(t, got.Usage.TotalTokens, 0)
	geminiCount(t, got.Usage.CacheReadTokens, 0)
	geminiCount(t, got.Usage.ReasoningTokens, 0)
	geminiCount(t, got.Usage.ToolPromptTokens, 0)
	for _, field := range []string{"cachedContentTokenCount", "thoughtsTokenCount", "toolUsePromptTokenCount"} {
		if !slices.Contains(got.Metadata.Diagnostics, "gemini_zero_default:"+field) {
			t.Fatalf("zero derivation not recorded: %s", field)
		}
	}
	for _, capture := range []*usageCapture{nil, {Complete: true}, {Complete: true, RawUsage: json.RawMessage(`{"promptTokenCount":1}`)}, {Complete: false, RawUsage: json.RawMessage(`{"promptTokenCount":1,"candidatesTokenCount":2}`)}} {
		unknown := normalizeUsage(&genai.GenerateContentResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{}}, "m", capture)
		if unknown.Usage.TotalTokens != nil || unknown.Usage.ReasoningTokens != nil {
			t.Fatalf("unknown counters defaulted: %#v", unknown)
		}
	}
	nilResponse := normalizeUsage(nil, "m", nil)
	if nilResponse.Usage.InputTokens != nil || nilResponse.Metadata.UsageComplete {
		t.Fatal("missing response became zero")
	}
}
