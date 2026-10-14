package openaicompatible

import (
	"encoding/json"

	openaisdk "github.com/openai/openai-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/internal/usagejson"
)

func normalizeUsage(response *openaisdk.ChatCompletion, requestedModel string, providerType model.ProviderType, complete bool) model.ModelUsage {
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
	for _, choice := range response.Choices {
		if choice.FinishReason != "" {
			record.Metadata.FinishReasons = append(record.Metadata.FinishReasons, choice.FinishReason)
		}
	}
	if providerType == model.ProviderTypeCerebras {
		// Only documented timing fields are permitted, never the whole response.
		if info := usagejson.Decode(envelope["time_info"], d); info != nil {
			allowed := usagejson.Object{}
			for _, key := range []string{"queue_time", "prompt_time", "completion_time", "total_time", "created"} {
				if raw, ok := info[key]; ok {
					var value float64
					if json.Unmarshal(raw, &value) == nil && value >= 0 {
						allowed[key] = raw
					}
				}
			}
			if len(allowed) > 0 {
				record.Metadata.ProviderMetadata, _ = json.Marshal(map[string]usagejson.Object{"time_info": allowed})
			}
		}
	}
	raw := envelope["usage"]
	usage := usagejson.Decode(raw, d)
	if usage == nil {
		return record
	}
	record.RawUsage = append(json.RawMessage(nil), raw...)
	record.Metadata.UsageComplete = complete
	prompt := usagejson.Decode(usage["prompt_tokens_details"], d)
	completion := usagejson.Decode(usage["completion_tokens_details"], d)
	u := &record.Usage
	u.InputTokens = usage.Count("prompt_tokens", "input_tokens", d)
	u.OutputTokens = usage.Count("completion_tokens", "output_tokens", d)
	u.ProviderTotalTokens = usage.Count("total_tokens", "provider_total_tokens", d)
	u.CacheReadTokens = prompt.Count("cached_tokens", "cache_read_tokens", d)
	u.ReasoningTokens = completion.Count("reasoning_tokens", "reasoning_tokens", d)
	if providerType == model.ProviderTypeFireworks {
		output := usagejson.Decode(usage["output_tokens_details"], d)
		alternate := output.Count("reasoning_tokens", "reasoning_tokens", d)
		primary, exists := completion["reasoning_tokens"]
		if exists && string(primary) != "null" {
			if u.ReasoningTokens != nil && alternate != nil && *u.ReasoningTokens != *alternate {
				u.ReasoningTokens = nil
				usagejson.Diagnostic(d, "reasoning_count_conflict")
			}
		} else {
			u.ReasoningTokens = alternate
		}
	}
	u.InputAudioTokens = prompt.Count("audio_tokens", "input_audio_tokens", d)
	u.OutputAudioTokens = completion.Count("audio_tokens", "output_audio_tokens", d)
	u.AcceptedPredictionTokens = completion.Count("accepted_prediction_tokens", "accepted_prediction_tokens", d)
	u.RejectedPredictionTokens = completion.Count("rejected_prediction_tokens", "rejected_prediction_tokens", d)
	u.UncachedInputTokens = usagejson.Difference("uncached_input_tokens", d, u.InputTokens, u.CacheReadTokens)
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
