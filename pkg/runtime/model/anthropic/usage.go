package anthropic

import (
	"encoding/json"
	"math"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// normalizeUsage reads the accumulated message JSON. The nested SDK Usage
// raw JSON can still describe message_start after cumulative deltas arrive.
func normalizeUsage(message *anthropicsdk.Message, requestedModel string, fiveMinuteCacheOnly bool, complete bool) model.ModelUsage {
	record := model.ModelUsage{ModelName: requestedModel, Metadata: model.ResponseMetadata{Version: 1, RequestedModel: requestedModel}}
	if message == nil {
		return record
	}
	record.Metadata.ResponseID = message.ID
	record.Metadata.ReturnedModel = string(message.Model)
	if message.Model != "" {
		record.ModelName = string(message.Model)
	}
	if message.StopReason != "" {
		record.Metadata.FinishReasons = []string{string(message.StopReason)}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(message.RawJSON()), &envelope); err != nil {
		record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "usage_capture_failed")
		return record
	}
	raw := envelope["usage"]
	if len(raw) == 0 || string(raw) == "null" {
		return record
	}
	record.RawUsage = append(json.RawMessage(nil), raw...)
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(raw, &usage); err != nil || usage == nil {
		record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "usage_capture_failed")
		return record
	}
	record.Metadata.UsageComplete = complete
	parseCount := func(fields map[string]json.RawMessage, key, normalized string) *int64 {
		value, exists := fields[key]
		if !exists || string(value) == "null" {
			return nil
		}
		var n int64
		if err := json.Unmarshal(value, &n); err != nil || n < 0 {
			record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "invalid_token_count:"+normalized)
			return nil
		}
		if n > math.MaxInt32 {
			record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "token_range_exceeded:"+normalized)
			return nil
		}
		return &n
	}
	nested := func(key string) map[string]json.RawMessage {
		var fields map[string]json.RawMessage
		if value, ok := usage[key]; ok && string(value) != "null" {
			if err := json.Unmarshal(value, &fields); err != nil {
				record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "usage_capture_failed")
			}
		}
		return fields
	}
	u := &record.Usage
	u.UncachedInputTokens = parseCount(usage, "input_tokens", "input_tokens")
	u.CacheReadTokens = parseCount(usage, "cache_read_input_tokens", "cache_read_tokens")
	u.CacheWriteTokens = parseCount(usage, "cache_creation_input_tokens", "cache_write_tokens")
	u.OutputTokens = parseCount(usage, "output_tokens", "output_tokens")
	u.ReasoningTokens = parseCount(nested("output_tokens_details"), "thinking_tokens", "reasoning_tokens")
	cache := nested("cache_creation")
	u.CacheWrite5mTokens = parseCount(cache, "ephemeral_5m_input_tokens", "cache_write_5m_tokens")
	u.CacheWrite1hTokens = parseCount(cache, "ephemeral_1h_input_tokens", "cache_write_1h_tokens")
	if fiveMinuteCacheOnly && u.CacheWriteTokens != nil && cache == nil {
		five, one := *u.CacheWriteTokens, int64(0)
		u.CacheWrite5mTokens = &five
		u.CacheWrite1hTokens = &one
		record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "anthropic_5m_cache_request_default")
	}
	sum := func(field string, values ...*int64) *int64 {
		var total int64
		for _, n := range values {
			if n == nil {
				return nil
			}
			if *n > math.MaxInt32-total {
				record.Metadata.Diagnostics = append(record.Metadata.Diagnostics, "token_range_exceeded:"+field)
				return nil
			}
			total += *n
		}
		return &total
	}
	u.InputTokens = sum("input_tokens", u.UncachedInputTokens, u.CacheReadTokens, u.CacheWriteTokens)
	if !complete {
		u.OutputTokens = nil
		u.ReasoningTokens = nil
	}
	u.TotalTokens = sum("total_tokens", u.InputTokens, u.OutputTokens)
	_ = json.Unmarshal(usage["service_tier"], &record.Metadata.ServiceTier)
	_ = json.Unmarshal(usage["inference_geo"], &record.Metadata.InferenceRegion)
	record.Metadata.Usage = *u
	return record
}
