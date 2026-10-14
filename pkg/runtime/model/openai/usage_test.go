package openai

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/openai/openai-go/responses"
)

func responseUsage(t *testing.T, usage string) *responses.Response {
	t.Helper()
	var response responses.Response
	if err := json.Unmarshal([]byte(`{"id":"r1","model":"returned","status":"incomplete","service_tier":"default","usage":`+usage+`}`), &response); err != nil {
		t.Fatal(err)
	}
	return &response
}
func assertUsageCount(t *testing.T, got *int64, want int64) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("got %v, want %d", got, want)
	}
}

func TestOpenAIUsageInclusive(t *testing.T) {
	raw := `{"input_tokens":160,"output_tokens":30,"total_tokens":190,"input_tokens_details":{"cached_tokens":40},"output_tokens_details":{"reasoning_tokens":10},"extra_counter":7}`
	got := normalizeUsage(responseUsage(t, raw), "requested", true)
	assertUsageCount(t, got.Usage.InputTokens, 160)
	assertUsageCount(t, got.Usage.OutputTokens, 30)
	assertUsageCount(t, got.Usage.TotalTokens, 190)
	assertUsageCount(t, got.Usage.UncachedInputTokens, 120)
	assertUsageCount(t, got.Usage.ReasoningTokens, 10)
	if string(got.RawUsage) != raw || got.Metadata.ResponseID != "r1" || got.Metadata.RequestedModel != "requested" || got.ModelName != "returned" || !got.Metadata.UsageComplete {
		t.Fatalf("response metadata/evidence lost: %#v", got)
	}
	if got.Usage.CacheWriteTokens != nil {
		t.Fatal("missing write count became zero")
	}
}

func TestOpenAIUsageCacheWrites(t *testing.T) {
	for _, tc := range []struct {
		name, write string
		want        *int64
		diagnostic  string
	}{
		{"positive", "20", new(int64(20)), ""},
		{"zero", "0", new(int64(0)), ""},
		{"negative", "-1", nil, "invalid_token_count:cache_write_tokens"},
		{"string", `"20"`, nil, "invalid_token_count:cache_write_tokens"},
		{"overflow", "9223372036854775808", nil, "token_range_exceeded:cache_write_tokens"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"input_tokens":160,"output_tokens":30,"input_tokens_details":{"cached_tokens":40,"cache_write_tokens":` + tc.write + `}}`
			got := normalizeUsage(responseUsage(t, raw), "m", true)
			if tc.want == nil {
				if got.Usage.CacheWriteTokens != nil || got.Usage.UncachedInputTokens != nil || !slices.Contains(got.Metadata.Diagnostics, tc.diagnostic) {
					t.Fatalf("invalid write count accepted: %#v", got)
				}
			} else {
				assertUsageCount(t, got.Usage.CacheWriteTokens, *tc.want)
				assertUsageCount(t, got.Usage.UncachedInputTokens, 120-*tc.want)
			}
			assertUsageCount(t, got.Usage.TotalTokens, 190)
			if string(got.RawUsage) != raw {
				t.Fatal("raw extension changed")
			}
		})
	}
	empty := normalizeUsage(responseUsage(t, `{"input_tokens":0,"output_tokens":0}`), "m", true)
	assertUsageCount(t, empty.Usage.TotalTokens, 0)
	missing := normalizeUsage(responseUsage(t, `null`), "m", true)
	if missing.Usage.InputTokens != nil || missing.Metadata.UsageComplete {
		t.Fatal("missing usage became complete zero")
	}
}
