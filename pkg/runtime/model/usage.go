package model

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/partite-ai/mesh/pkg/log"
)

// Usage contains normalized counts. Nil means unknown; cache and reasoning
// counts are subsets of inclusive input and output, not additional tokens.
type Usage struct {
	InputTokens              *int64           `json:"input_tokens"`
	OutputTokens             *int64           `json:"output_tokens"`
	TotalTokens              *int64           `json:"total_tokens"`
	UncachedInputTokens      *int64           `json:"uncached_input_tokens"`
	CacheReadTokens          *int64           `json:"cache_read_tokens"`
	CacheWriteTokens         *int64           `json:"cache_write_tokens"`
	ReasoningTokens          *int64           `json:"reasoning_tokens"`
	InputAudioTokens         *int64           `json:"input_audio_tokens"`
	OutputAudioTokens        *int64           `json:"output_audio_tokens"`
	CacheWrite5mTokens       *int64           `json:"cache_write_5m_tokens"`
	CacheWrite1hTokens       *int64           `json:"cache_write_1h_tokens"`
	ToolPromptTokens         *int64           `json:"tool_prompt_tokens"`
	ProviderTotalTokens      *int64           `json:"provider_total_tokens"`
	AcceptedPredictionTokens *int64           `json:"accepted_prediction_tokens"`
	RejectedPredictionTokens *int64           `json:"rejected_prediction_tokens"`
	ModalityTokens           []ModalityTokens `json:"modality_tokens"`
}

type ModalityTokens struct {
	Modality    string `json:"modality"`
	Input       *int64 `json:"input"`
	Output      *int64 `json:"output"`
	CachedInput *int64 `json:"cached_input"`
	ToolInput   *int64 `json:"tool_input"`
}

type ResponseMetadata struct {
	Version           int             `json:"version"`
	ResponseID        string          `json:"response_id"`
	RequestedModel    string          `json:"requested_model"`
	ReturnedModel     string          `json:"returned_model"`
	FinishReasons     []string        `json:"finish_reasons"`
	ServiceTier       string          `json:"service_tier"`
	SystemFingerprint string          `json:"system_fingerprint"`
	InferenceRegion   string          `json:"inference_region"`
	TrafficType       string          `json:"traffic_type"`
	RequestModalities []string        `json:"request_modalities"`
	UsageComplete     bool            `json:"usage_complete"`
	Usage             Usage           `json:"usage"`
	Diagnostics       []string        `json:"diagnostics"`
	ProviderMetadata  json.RawMessage `json:"provider_metadata"`
}

type CostStatus string

const (
	CostComplete    CostStatus = "complete"
	CostPartial     CostStatus = "partial"
	CostUnavailable CostStatus = "unavailable"
)

type CostComponent struct {
	Kind        string  `json:"kind"`
	Tokens      int64   `json:"tokens"`
	USDPerToken float64 `json:"usd_per_token"`
	AmountUSD   float64 `json:"amount_usd"`
}

type CostBreakdown struct {
	Version              int             `json:"version"`
	Currency             string          `json:"currency"`
	Status               CostStatus      `json:"status"`
	Source               string          `json:"source"`
	PricingModelID       string          `json:"pricing_model_id"`
	LongContextThreshold *int64          `json:"long_context_threshold"`
	Components           []CostComponent `json:"components"`
	KnownSubtotalUSD     float64         `json:"known_subtotal_usd"`
	TotalUSD             *float64        `json:"total_usd"`
	UnpricedCategories   []string        `json:"unpriced_categories"`
	Limitations          []string        `json:"limitations"`
}

type CostInput struct {
	ProviderType   ProviderType
	RequestedModel string
	ReturnedModel  string
	Usage          Usage
	Metadata       ResponseMetadata
}

// CostProvider implementations must be safe for concurrent calls. Pricing
// errors do not fail inference. The dependency is captured at construction.
type CostProvider interface {
	CalculateCost(ctx context.Context, input CostInput) (*CostBreakdown, error)
}

type ModelOptions struct {
	ProviderType ProviderType
	CostProvider CostProvider
}

type ModelUsage struct {
	ModelName string
	Usage     Usage
	RawUsage  json.RawMessage
	Metadata  ResponseMetadata
	Cost      *CostBreakdown
}

// CompleteModelUsage validates normalized evidence before optional pricing.
// Raw provider evidence is retained even when normalized values are invalid.
func CompleteModelUsage(ctx context.Context, options ModelOptions, record ModelUsage) ModelUsage {
	record.Metadata.Diagnostics = slices.Clone(record.Metadata.Diagnostics)
	record.Usage.ModalityTokens = slices.Clone(record.Usage.ModalityTokens)
	validateUsage(&record.Usage, &record.Metadata.Diagnostics)
	record.Metadata.Version = 1
	record.Metadata.Usage = record.Usage
	record.Cost = nil
	if options.CostProvider == nil {
		return record
	}
	cost, err := options.CostProvider.CalculateCost(ctx, CostInput{
		ProviderType: options.ProviderType, RequestedModel: record.Metadata.RequestedModel,
		ReturnedModel: record.Metadata.ReturnedModel, Usage: record.Usage, Metadata: record.Metadata,
	})
	if err != nil {
		// Do not log provider error text: a third-party provider can include content.
		log.Warn(ctx, "model pricing failed", "provider_type", options.ProviderType, "reason", "cost_provider_error")
		record.Cost = unavailableCost("cost_provider_error")
		return record
	}
	if err := validateCostBreakdown(cost); err != nil {
		log.Warn(ctx, "model pricing result invalid", "provider_type", options.ProviderType, "reason", "invalid_cost_result")
		record.Cost = unavailableCost("invalid_cost_result")
		return record
	}
	record.Cost = cost
	return record
}

func unavailableCost(reason string) *CostBreakdown {
	return &CostBreakdown{Version: 1, Currency: "USD", Status: CostUnavailable, Limitations: []string{reason}}
}

func validateUsage(u *Usage, diagnostics *[]string) {
	diagnose := func(code string) {
		if !slices.Contains(*diagnostics, code) {
			*diagnostics = append(*diagnostics, code)
		}
	}
	check := func(field string, value **int64) {
		if *value == nil {
			return
		}
		switch {
		case **value < 0:
			*value = nil
			diagnose("invalid_token_count:" + field)
		case **value > math.MaxInt32:
			*value = nil
			diagnose("token_range_exceeded:" + field)
		}
	}
	for _, field := range []struct {
		name  string
		value **int64
	}{
		{"input_tokens", &u.InputTokens}, {"output_tokens", &u.OutputTokens}, {"total_tokens", &u.TotalTokens},
		{"uncached_input_tokens", &u.UncachedInputTokens}, {"cache_read_tokens", &u.CacheReadTokens}, {"cache_write_tokens", &u.CacheWriteTokens},
		{"reasoning_tokens", &u.ReasoningTokens}, {"input_audio_tokens", &u.InputAudioTokens}, {"output_audio_tokens", &u.OutputAudioTokens},
		{"cache_write_5m_tokens", &u.CacheWrite5mTokens}, {"cache_write_1h_tokens", &u.CacheWrite1hTokens},
		{"tool_prompt_tokens", &u.ToolPromptTokens}, {"provider_total_tokens", &u.ProviderTotalTokens},
		{"accepted_prediction_tokens", &u.AcceptedPredictionTokens}, {"rejected_prediction_tokens", &u.RejectedPredictionTokens},
	} {
		check(field.name, field.value)
	}
	for i := range u.ModalityTokens {
		m := &u.ModalityTokens[i]
		for _, field := range []struct {
			name  string
			value **int64
		}{
			{"input", &m.Input}, {"output", &m.Output}, {"cached_input", &m.CachedInput}, {"tool_input", &m.ToolInput},
		} {
			check("modality_tokens."+field.name, field.value)
		}
	}
	subset := func(name string, value **int64, total *int64) {
		if *value != nil && total != nil && **value > *total {
			*value = nil
			diagnose("invalid_token_count:" + name)
		}
	}
	subset("cache_read_tokens", &u.CacheReadTokens, u.InputTokens)
	subset("cache_write_tokens", &u.CacheWriteTokens, u.InputTokens)
	if u.InputTokens != nil && u.CacheReadTokens != nil && u.CacheWriteTokens != nil && *u.CacheReadTokens+*u.CacheWriteTokens > *u.InputTokens {
		u.CacheReadTokens = nil
		u.CacheWriteTokens = nil
		diagnose("invalid_token_count:cache_read_tokens")
		diagnose("invalid_token_count:cache_write_tokens")
	}
	subset("uncached_input_tokens", &u.UncachedInputTokens, u.InputTokens)
	subset("reasoning_tokens", &u.ReasoningTokens, u.OutputTokens)
	subset("input_audio_tokens", &u.InputAudioTokens, u.InputTokens)
	subset("output_audio_tokens", &u.OutputAudioTokens, u.OutputTokens)
	subset("cache_write_5m_tokens", &u.CacheWrite5mTokens, u.CacheWriteTokens)
	subset("cache_write_1h_tokens", &u.CacheWrite1hTokens, u.CacheWriteTokens)
	if u.InputTokens != nil && u.OutputTokens != nil {
		total := *u.InputTokens + *u.OutputTokens
		if total > math.MaxInt32 {
			u.TotalTokens = nil
			diagnose("token_range_exceeded:total_tokens")
		} else {
			if u.TotalTokens != nil && *u.TotalTokens != total {
				diagnose("invalid_token_count:total_tokens")
				u.TotalTokens = nil
			}
		}
		if u.ProviderTotalTokens != nil && *u.ProviderTotalTokens != total {
			diagnose("provider_total_mismatch")
		}
	} else {
		u.TotalTokens = nil
	}
}

// ValidateUsage checks a received normalized snapshot without changing it.
// A differing provider total is evidence, not an invalid normalized total.
func ValidateUsage(usage Usage) error {
	usage.ModalityTokens = slices.Clone(usage.ModalityTokens)
	if usage.TotalTokens != nil && (usage.InputTokens == nil || usage.OutputTokens == nil) {
		return fmt.Errorf("total requires input and output")
	}
	var diagnostics []string
	validateUsage(&usage, &diagnostics)
	for _, code := range diagnostics {
		if code != "provider_total_mismatch" {
			return fmt.Errorf("invalid normalized usage")
		}
	}
	if usage.InputTokens != nil && usage.UncachedInputTokens != nil && usage.CacheReadTokens != nil && usage.CacheWriteTokens != nil && *usage.UncachedInputTokens+*usage.CacheReadTokens+*usage.CacheWriteTokens != *usage.InputTokens {
		return fmt.Errorf("inconsistent input decomposition")
	}
	return nil
}

// ValidateCostBreakdown checks an immutable pricing snapshot. It does not price
// or change the snapshot and uses the shared absolute/relative USD tolerance.
func ValidateCostBreakdown(cost *CostBreakdown) error { return validateCostBreakdown(cost) }
func finiteNonnegative(v float64) bool                { return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func costAmountsEqual(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(1e-12, 1e-9*math.Max(math.Abs(a), math.Abs(b)))
}

func validateCostBreakdown(c *CostBreakdown) error {
	if c == nil {
		return fmt.Errorf("nil cost")
	}
	if c.Version != 1 || c.Currency != "USD" || !finiteNonnegative(c.KnownSubtotalUSD) {
		return fmt.Errorf("invalid cost header")
	}
	if c.LongContextThreshold != nil && *c.LongContextThreshold < 0 {
		return fmt.Errorf("invalid threshold")
	}
	seen := make(map[string]bool, len(c.Components))
	subtotal := 0.0
	for _, component := range c.Components {
		switch component.Kind {
		case "input", "output", "cache_read", "cache_write", "reasoning", "input_audio":
		default:
			return fmt.Errorf("invalid component kind")
		}
		if seen[component.Kind] {
			return fmt.Errorf("duplicate component kind")
		}
		seen[component.Kind] = true
		if component.Tokens < 0 || !finiteNonnegative(component.USDPerToken) || !finiteNonnegative(component.AmountUSD) || (component.Tokens > 0 && component.USDPerToken == 0) {
			return fmt.Errorf("invalid component")
		}
		amount := float64(component.Tokens) * component.USDPerToken
		if !finiteNonnegative(amount) || !costAmountsEqual(component.AmountUSD, amount) {
			return fmt.Errorf("invalid component amount")
		}
		subtotal += component.AmountUSD
	}
	if !finiteNonnegative(subtotal) || !costAmountsEqual(subtotal, c.KnownSubtotalUSD) {
		return fmt.Errorf("invalid subtotal")
	}
	switch c.Status {
	case CostComplete:
		if c.TotalUSD == nil || !finiteNonnegative(*c.TotalUSD) || !costAmountsEqual(*c.TotalUSD, subtotal) || len(c.Limitations) > 0 || len(c.UnpricedCategories) > 0 {
			return fmt.Errorf("invalid complete cost")
		}
	case CostPartial:
		if c.TotalUSD != nil || len(c.Limitations)+len(c.UnpricedCategories) == 0 || len(c.Components) == 0 {
			return fmt.Errorf("invalid partial cost")
		}
	case CostUnavailable:
		if c.TotalUSD != nil || len(c.Components) > 0 || len(c.Limitations)+len(c.UnpricedCategories) == 0 {
			return fmt.Errorf("invalid unavailable cost")
		}
	default:
		return fmt.Errorf("invalid cost status")
	}
	return nil
}
