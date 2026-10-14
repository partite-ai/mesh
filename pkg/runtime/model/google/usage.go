package google

import (
	"encoding/json"
	"slices"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/internal/usagejson"
	"google.golang.org/genai"
)

func normalizeUsage(response *genai.GenerateContentResponse, requestedModel string, capture *usageCapture) model.ModelUsage {
	record := model.ModelUsage{ModelName: requestedModel, Metadata: model.ResponseMetadata{Version: 1, RequestedModel: requestedModel}}
	if response == nil {
		return record
	}
	record.Metadata.ResponseID = response.ResponseID
	record.Metadata.ReturnedModel = response.ModelVersion
	if response.ModelVersion != "" {
		record.ModelName = response.ModelVersion
	}
	for _, candidate := range response.Candidates {
		if candidate != nil && candidate.FinishReason != "" {
			record.Metadata.FinishReasons = append(record.Metadata.FinishReasons, string(candidate.FinishReason))
		}
	}
	if capture != nil {
		record.RawUsage = slices.Clone(capture.RawUsage)
		record.Metadata.ProviderMetadata = slices.Clone(capture.ProviderMetadata)
		record.Metadata.Diagnostics = slices.Clone(capture.Diagnostics)
	}
	d := &record.Metadata.Diagnostics
	u := &record.Usage
	if capture == nil || !capture.Complete {
		// Positive SDK observations are distinguishable from omitted zeros. They
		// cannot establish a complete response or a final inclusive output total.
		if usage := response.UsageMetadata; usage != nil {
			positive := func(n int32) *int64 {
				if n <= 0 {
					return nil
				}
				v := int64(n)
				return &v
			}
			u.InputTokens = positive(usage.PromptTokenCount)
			u.CacheReadTokens = positive(usage.CachedContentTokenCount)
			u.ReasoningTokens = positive(usage.ThoughtsTokenCount)
			u.ToolPromptTokens = positive(usage.ToolUsePromptTokenCount)
			u.ProviderTotalTokens = positive(usage.TotalTokenCount)
		}
		usagejson.Diagnostic(d, "usage_capture_failed")
		record.Metadata.Usage = *u
		return record
	}
	usage := usagejson.Decode(record.RawUsage, d)
	if usage == nil {
		return record
	}
	record.Metadata.UsageComplete = true
	u.InputTokens = usage.Count("promptTokenCount", "input_tokens", d)
	candidates := usage.Count("candidatesTokenCount", "output_tokens", d)
	optionalCount := func(key, field string) *int64 {
		n := usage.Count(key, field, d)
		if _, exists := usage[key]; !exists && u.InputTokens != nil && candidates != nil {
			zero := int64(0)
			n = &zero
			usagejson.Diagnostic(d, "gemini_zero_default:"+key)
		}
		return n
	}
	u.CacheReadTokens = optionalCount("cachedContentTokenCount", "cache_read_tokens")
	u.ReasoningTokens = optionalCount("thoughtsTokenCount", "reasoning_tokens")
	u.ToolPromptTokens = optionalCount("toolUsePromptTokenCount", "tool_prompt_tokens")
	u.ProviderTotalTokens = usage.Count("totalTokenCount", "provider_total_tokens", d)
	u.OutputTokens = usagejson.Sum("output_tokens", d, candidates, u.ReasoningTokens)
	u.TotalTokens = usagejson.Sum("total_tokens", d, u.InputTokens, u.OutputTokens)
	u.UncachedInputTokens = usagejson.Difference("uncached_input_tokens", d, u.InputTokens, u.CacheReadTokens)
	if u.TotalTokens != nil && u.ProviderTotalTokens != nil && *u.TotalTokens != *u.ProviderTotalTokens {
		usagejson.Diagnostic(d, "provider_total_mismatch")
	}
	record.Metadata.TrafficType = usage.String("trafficType")
	indices := map[string]int{}
	for _, detail := range []struct {
		key   string
		field string
	}{
		{"promptTokensDetails", "input"}, {"candidatesTokensDetails", "output"}, {"cacheTokensDetails", "cached_input"}, {"toolUsePromptTokensDetails", "tool_input"},
	} {
		raw, exists := usage[detail.key]
		if !exists {
			continue
		}
		var values []usagejson.Object
		if err := json.Unmarshal(raw, &values); err != nil {
			usagejson.Diagnostic(d, "usage_capture_failed")
			continue
		}
		for _, value := range values {
			modality := value.String("modality")
			if modality == "" {
				usagejson.Diagnostic(d, "usage_capture_failed")
				continue
			}
			i, exists := indices[modality]
			if !exists {
				i = len(u.ModalityTokens)
				indices[modality] = i
				u.ModalityTokens = append(u.ModalityTokens, model.ModalityTokens{Modality: modality})
			}
			count := value.Count("tokenCount", "modality_tokens."+detail.field, d)
			m := &u.ModalityTokens[i]
			switch detail.field {
			case "input":
				m.Input = count
			case "output":
				m.Output = count
			case "cached_input":
				m.CachedInput = count
			case "tool_input":
				m.ToolInput = count
			}
		}
	}
	for _, m := range u.ModalityTokens {
		if m.Modality == "AUDIO" {
			u.InputAudioTokens = m.Input
			u.OutputAudioTokens = m.Output
		}
	}
	record.Metadata.Usage = *u
	return record
}
