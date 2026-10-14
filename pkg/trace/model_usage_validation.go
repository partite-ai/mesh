package trace

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/optional"
)

// ValidateModelTraceRecord validates received measurements. It does not change
// an incoming snapshot, call a pricing provider, or require new fields on old clients.
func ValidateModelTraceRecord(record *ModelTraceRecord) error {
	if record == nil {
		return fmt.Errorf("nil model trace")
	}
	count := func(n optional.Optional[int]) *int64 {
		if !n.HasValue() {
			return nil
		}
		v := int64(n.Value())
		return &v
	}
	usage := model.Usage{InputTokens: count(record.TokensIn), OutputTokens: count(record.TokensOut), TotalTokens: count(record.TokensTotal), UncachedInputTokens: count(record.TokensUncachedIn), CacheReadTokens: count(record.TokensCacheRead), CacheWriteTokens: count(record.TokensCacheWrite), ReasoningTokens: count(record.TokensReasoning)}
	if err := model.ValidateUsage(usage); err != nil {
		return err
	}
	if record.Metadata.HasValue() {
		var metadata model.ResponseMetadata
		if err := decodeSnapshot(record.Metadata.Value(), &metadata); err != nil {
			return fmt.Errorf("invalid metadata: %w", err)
		}
		if metadata.Version != 1 {
			return fmt.Errorf("invalid metadata version")
		}
		if err := model.ValidateUsage(metadata.Usage); err != nil {
			return err
		}
		providerMetadata := bytes.TrimSpace(metadata.ProviderMetadata)
		if len(providerMetadata) > 0 && !bytes.Equal(providerMetadata, []byte("null")) && providerMetadata[0] != '{' {
			return fmt.Errorf("provider metadata must be an object")
		}
		pairs := [][2]*int64{{usage.InputTokens, metadata.Usage.InputTokens}, {usage.OutputTokens, metadata.Usage.OutputTokens}, {usage.TotalTokens, metadata.Usage.TotalTokens}, {usage.UncachedInputTokens, metadata.Usage.UncachedInputTokens}, {usage.CacheReadTokens, metadata.Usage.CacheReadTokens}, {usage.CacheWriteTokens, metadata.Usage.CacheWriteTokens}, {usage.ReasoningTokens, metadata.Usage.ReasoningTokens}}
		for _, pair := range pairs {
			if (pair[0] == nil) != (pair[1] == nil) || (pair[0] != nil && *pair[0] != *pair[1]) {
				return fmt.Errorf("metadata token disagreement")
			}
		}
	}
	if record.CostTotal.HasValue() {
		n := record.CostTotal.Value()
		if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) || !record.CostBreakdown.HasValue() {
			return fmt.Errorf("invalid cost total")
		}
	}
	if record.CostBreakdown.HasValue() {
		var cost model.CostBreakdown
		if err := decodeSnapshot(record.CostBreakdown.Value(), &cost); err != nil {
			return fmt.Errorf("invalid cost breakdown: %w", err)
		}
		if err := model.ValidateCostBreakdown(&cost); err != nil {
			return err
		}
		for _, component := range cost.Components {
			if component.Tokens > math.MaxInt32 {
				return fmt.Errorf("cost token range exceeded")
			}
		}
		if (cost.Source != "" && cost.Source != "modelcatalog.LookupCosts") || (cost.Status != model.CostUnavailable && (cost.Source != "modelcatalog.LookupCosts" || cost.PricingModelID == "")) {
			return fmt.Errorf("invalid cost provenance")
		}
		if (cost.Status == model.CostComplete) != record.CostTotal.HasValue() {
			return fmt.Errorf("cost status disagreement")
		}
		if record.CostTotal.HasValue() {
			a, b := record.CostTotal.Value(), *cost.TotalUSD
			if math.Abs(a-b) > math.Max(1e-12, 1e-9*math.Max(math.Abs(a), math.Abs(b))) {
				return fmt.Errorf("cost total disagreement")
			}
		}
	}
	return nil
}

func decodeSnapshot(raw json.RawMessage, target any) error {
	if !json.Valid(raw) {
		return fmt.Errorf("snapshot must contain one valid JSON object")
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return fmt.Errorf("snapshot must be an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
