package model

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
)

type usageCostFunc func(context.Context, CostInput) (*CostBreakdown, error)

func (f usageCostFunc) CalculateCost(ctx context.Context, input CostInput) (*CostBreakdown, error) {
	return f(ctx, input)
}

func TestCompleteModelUsageNilProvider(t *testing.T) {
	zero := int64(0)
	raw := json.RawMessage(`{"input_tokens":0,"vendor_extra":true}`)
	got := CompleteModelUsage(t.Context(), ModelOptions{}, ModelUsage{Usage: Usage{InputTokens: &zero}, RawUsage: raw})
	if got.Cost != nil || got.Metadata.Version != 1 || got.Usage.InputTokens == nil || *got.Usage.InputTokens != 0 {
		t.Fatalf("known zero lost: %#v", got)
	}
	if !reflect.DeepEqual(got.Metadata.Usage, got.Usage) || string(got.RawUsage) != string(raw) {
		t.Fatal("normalized/raw evidence changed")
	}
}

func TestCompleteModelUsageProviderFailure(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		f            usageCostFunc
	}{
		{"error", "cost_provider_error", func(context.Context, CostInput) (*CostBreakdown, error) { return nil, errors.New("price failure") }},
		{"nil", "invalid_cost_result", func(context.Context, CostInput) (*CostBreakdown, error) { return nil, nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := int64(10)
			got := CompleteModelUsage(t.Context(), ModelOptions{CostProvider: tc.f}, ModelUsage{Usage: Usage{InputTokens: &n}})
			if got.Cost == nil || got.Cost.Status != CostUnavailable || got.Cost.TotalUSD != nil || !slices.Contains(got.Cost.Limitations, tc.reason) {
				t.Fatalf("failure not isolated: %#v", got.Cost)
			}
			if got.Usage.InputTokens == nil || *got.Usage.InputTokens != 10 {
				t.Fatal("pricing erased usage")
			}
		})
	}
}

func validUsageCost() *CostBreakdown {
	total := 0.1
	return &CostBreakdown{Version: 1, Currency: "USD", Status: CostComplete, Source: "modelcatalog.LookupCosts", PricingModelID: "m", Components: []CostComponent{{Kind: "input", Tokens: 10, USDPerToken: .01, AmountUSD: .1}}, KnownSubtotalUSD: .1, TotalUSD: &total}
}

func TestCompleteModelUsageInvalidResult(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*CostBreakdown)
	}{
		{"currency", func(c *CostBreakdown) { c.Currency = "EUR" }},
		{"version", func(c *CostBreakdown) { c.Version = 2 }},
		{"status", func(c *CostBreakdown) { c.Status = "bad" }},
		{"negative", func(c *CostBreakdown) { c.Components[0].Tokens = -1 }},
		{"rate", func(c *CostBreakdown) { c.Components[0].USDPerToken = math.Inf(1) }},
		{"amount", func(c *CostBreakdown) { c.Components[0].AmountUSD = .2 }},
		{"subtotal", func(c *CostBreakdown) { c.KnownSubtotalUSD = .2 }},
		{"total", func(c *CostBreakdown) { *c.TotalUSD = .2 }},
		{"unknown_kind", func(c *CostBreakdown) { c.Components[0].Kind = "other" }},
		{"duplicate_kind", func(c *CostBreakdown) { c.Components = append(c.Components, c.Components[0]) }},
		{"complete_with_limit", func(c *CostBreakdown) { c.Limitations = []string{"usage_incomplete"} }},
		{"partial_with_total", func(c *CostBreakdown) { c.Status = CostPartial; c.Limitations = []string{"usage_incomplete"} }},
		{"partial_without_reason", func(c *CostBreakdown) { c.Status = CostPartial; c.TotalUSD = nil }},
		{"unavailable_with_components", func(c *CostBreakdown) {
			c.Status = CostUnavailable
			c.TotalUSD = nil
			c.Limitations = []string{"catalog_price_missing"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cost := validUsageCost()
			tc.change(cost)
			got := CompleteModelUsage(t.Context(), ModelOptions{CostProvider: usageCostFunc(func(context.Context, CostInput) (*CostBreakdown, error) { return cost, nil })}, ModelUsage{})
			if got.Cost == nil || got.Cost.Status != CostUnavailable || !slices.Contains(got.Cost.Limitations, "invalid_cost_result") {
				t.Fatalf("invalid cost accepted: %#v", got.Cost)
			}
		})
	}
}

func TestCompleteModelUsageRangeValidation(t *testing.T) {
	neg, over, input, cached, reason := int64(-1), int64(math.MaxInt32)+1, int64(10), int64(11), int64(3)
	raw := json.RawMessage(`{"input_tokens":-1}`)
	got := CompleteModelUsage(t.Context(), ModelOptions{}, ModelUsage{Usage: Usage{InputTokens: &neg, OutputTokens: &over}, RawUsage: raw})
	if got.Usage.InputTokens != nil || got.Usage.OutputTokens != nil || !slices.Contains(got.Metadata.Diagnostics, "invalid_token_count:input_tokens") || !slices.Contains(got.Metadata.Diagnostics, "token_range_exceeded:output_tokens") || string(got.RawUsage) != string(raw) {
		t.Fatalf("invalid range accepted: %#v", got)
	}
	got = CompleteModelUsage(t.Context(), ModelOptions{}, ModelUsage{Usage: Usage{InputTokens: &input, CacheReadTokens: &cached, OutputTokens: &input, ReasoningTokens: &reason}})
	if got.Usage.CacheReadTokens != nil || got.Usage.ReasoningTokens == nil {
		t.Fatal("subset validation erased safe evidence or accepted excessive cache")
	}
	if !reflect.DeepEqual(got.Metadata.Usage, got.Usage) {
		t.Fatal("metadata has stale usage")
	}
}

func TestCompleteModelUsageProviderInput(t *testing.T) {
	n := int64(-1)
	ctx := context.WithValue(t.Context(), struct{}{}, "marker")
	provider := usageCostFunc(func(gotCtx context.Context, input CostInput) (*CostBreakdown, error) {
		if gotCtx != ctx || input.ProviderType != ProviderTypeFireworks || input.RequestedModel != "requested" || input.ReturnedModel != "returned" || input.Usage.InputTokens != nil || !reflect.DeepEqual(input.Usage, input.Metadata.Usage) {
			t.Fatalf("wrong pricing input: %#v", input)
		}
		return validUsageCost(), nil
	})
	got := CompleteModelUsage(ctx, ModelOptions{ProviderType: ProviderTypeFireworks, CostProvider: provider}, ModelUsage{Usage: Usage{InputTokens: &n}, Metadata: ResponseMetadata{RequestedModel: "requested", ReturnedModel: "returned"}})
	if got.Cost.Status != CostComplete || *got.Cost.TotalUSD != .1 {
		t.Fatalf("valid cost rejected: %#v", got.Cost)
	}
}

func TestCompleteModelUsageInvalidTotalsStayUnknown(t *testing.T) {
	in, out, invalid := int64(10), int64(20), int64(-1)
	got := CompleteModelUsage(t.Context(), ModelOptions{}, ModelUsage{Usage: Usage{InputTokens: &in, OutputTokens: &out, TotalTokens: &invalid}})
	if got.Usage.TotalTokens != nil {
		t.Fatal("invalid total was replaced with a guessed count")
	}
	wrong := int64(40)
	got = CompleteModelUsage(t.Context(), ModelOptions{}, ModelUsage{Usage: Usage{InputTokens: &in, OutputTokens: &out, TotalTokens: &wrong}})
	if got.Usage.TotalTokens != nil {
		t.Fatal("inconsistent normalized total accepted")
	}
}
