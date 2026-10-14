package openai

import (
	"encoding/json"

	"github.com/openai/openai-go/responses"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/internal/usagejson"
)

func normalizeUsage(response *responses.Response, requestedModel string, complete bool) model.ModelUsage {
	record := model.ModelUsage{ModelName: requestedModel, Metadata: model.ResponseMetadata{Version: 1, RequestedModel: requestedModel}}
	if response == nil {
		return record
	}
	d := &record.Metadata.Diagnostics
	envelope := usagejson.Decode(json.RawMessage(response.RawJSON()), d)
	record.Metadata.ResponseID = response.ID
	record.Metadata.ReturnedModel = response.Model
	if response.Model != "" {
		record.ModelName = response.Model
	}
	record.Metadata.ServiceTier = envelope.String("service_tier")
	record.Metadata.SystemFingerprint = envelope.String("system_fingerprint")
	if response.Status != "" {
		record.Metadata.FinishReasons = []string{string(response.Status)}
	}
	raw := envelope["usage"]
	usage := usagejson.Decode(raw, d)
	if usage == nil {
		return record
	}
	record.RawUsage = append(json.RawMessage(nil), raw...)
	record.Metadata.UsageComplete = complete
	input := usagejson.Decode(usage["input_tokens_details"], d)
	output := usagejson.Decode(usage["output_tokens_details"], d)
	u := &record.Usage
	u.InputTokens = usage.Count("input_tokens", "input_tokens", d)
	u.OutputTokens = usage.Count("output_tokens", "output_tokens", d)
	u.ProviderTotalTokens = usage.Count("total_tokens", "provider_total_tokens", d)
	u.CacheReadTokens = input.Count("cached_tokens", "cache_read_tokens", d)
	u.CacheWriteTokens = input.Count("cache_write_tokens", "cache_write_tokens", d)
	u.ReasoningTokens = output.Count("reasoning_tokens", "reasoning_tokens", d)
	u.InputAudioTokens = input.Count("audio_tokens", "input_audio_tokens", d)
	u.OutputAudioTokens = output.Count("audio_tokens", "output_audio_tokens", d)
	u.AcceptedPredictionTokens = output.Count("accepted_prediction_tokens", "accepted_prediction_tokens", d)
	u.RejectedPredictionTokens = output.Count("rejected_prediction_tokens", "rejected_prediction_tokens", d)
	if _, reported := input["cache_write_tokens"]; reported {
		u.UncachedInputTokens = usagejson.Difference("uncached_input_tokens", d, u.InputTokens, u.CacheReadTokens, u.CacheWriteTokens)
	} else {
		// Writes remain unknown. Catalog pricing separately determines whether the
		// absent write quantity is required; ordinary cached-input models use this split.
		u.UncachedInputTokens = usagejson.Difference("uncached_input_tokens", d, u.InputTokens, u.CacheReadTokens)
	}
	if !complete {
		u.OutputTokens = nil
		u.ReasoningTokens = nil
	}
	u.TotalTokens = usagejson.Sum("total_tokens", d, u.InputTokens, u.OutputTokens)
	if u.TotalTokens != nil && u.ProviderTotalTokens != nil && *u.TotalTokens != *u.ProviderTotalTokens {
		usagejson.Diagnostic(d, "provider_total_mismatch")
	}
	record.Metadata.Usage = *u
	return record
}
