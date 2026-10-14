package trace

import (
	"context"
	"encoding/json"
	"testing"

	store "github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type usageProvider struct {
	Provider
	record *ModelTraceRecord
}

func (p *usageProvider) createTraceMessage(context.Context, EncodedTraceHopID, store.TraceRole, serializable.Value, bool, optional.Optional[string]) (EncodedTraceMessageID, error) {
	return "message", nil
}
func (p *usageProvider) createModelTrace(_ context.Context, r *ModelTraceRecord) error {
	p.record = r
	return nil
}
func TestModelUsageSnapshotCopy(t *testing.T) {
	p := &usageProvider{}
	ctx := AgentStart(WithHopID(WithProvider(t.Context(), p), "hop"))
	SetModelConfig(ctx, model.ProviderTypeFireworks, map[string]any{"model": "m"})
	n, total := int64(160), .1
	raw := json.RawMessage(`{"input_tokens":160}`)
	usage := model.ModelUsage{ModelName: "m", Usage: model.Usage{InputTokens: &n, ModalityTokens: []model.ModalityTokens{{Modality: "TEXT", Input: &n}}}, RawUsage: raw, Metadata: model.ResponseMetadata{Version: 1, FinishReasons: []string{"stop"}, Diagnostics: []string{"marker"}, ProviderMetadata: json.RawMessage(`{"timing":1}`)}, Cost: &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostComplete, TotalUSD: &total, KnownSubtotalUSD: .1, Components: []model.CostComponent{{Kind: "input", Tokens: 160, USDPerToken: .1 / 160, AmountUSD: .1}}}}
	SetModelUsage(ctx, usage)
	n = 999
	total = 999
	raw[0] = 'x'
	usage.Metadata.FinishReasons[0] = "changed"
	usage.Metadata.Diagnostics[0] = "changed"
	usage.Metadata.ProviderMetadata[0] = 'x'
	usage.Usage.ModalityTokens[0].Modality = "changed"
	usage.Cost.Components[0].Tokens = 999
	AgentEnd(ctx, nil)
	if p.record == nil || p.record.TokensIn.Value() != 160 || p.record.CostTotal.Value() != .1 || string(p.record.Usage.Value()) != `{"input_tokens":160}` {
		t.Fatalf("snapshot aliases caller: %#v", p.record)
	}
	var metadata model.ResponseMetadata
	if err := json.Unmarshal(p.record.Metadata.Value(), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.FinishReasons[0] != "stop" || metadata.Diagnostics[0] != "marker" || metadata.Usage.ModalityTokens[0].Modality != "TEXT" || *metadata.Usage.ModalityTokens[0].Input != 160 {
		t.Fatal("nested metadata aliases caller")
	}
	var cost model.CostBreakdown
	if err := json.Unmarshal(p.record.CostBreakdown.Value(), &cost); err != nil {
		t.Fatal(err)
	}
	if cost.Components[0].Tokens != 160 {
		t.Fatal("cost components alias caller")
	}
}
func TestModelUsageInvalidOptionalJSONPreservesScalars(t *testing.T) {
	p := &usageProvider{}
	ctx := AgentStart(WithHopID(WithProvider(t.Context(), p), "hop"))
	n := int64(10)
	SetModelConfig(ctx, model.ProviderTypeOpenAI, func() {})
	SetModelUsage(ctx, model.ModelUsage{Usage: model.Usage{InputTokens: &n}, RawUsage: json.RawMessage(`invalid`), Metadata: model.ResponseMetadata{ProviderMetadata: json.RawMessage(`invalid`)}})
	AgentError(ctx, nil, context.Canceled)
	if p.record == nil || p.record.TokensIn.Value() != 10 || p.record.Config.HasValue() || p.record.Usage.HasValue() || p.record.Metadata.HasValue() {
		t.Fatalf("invalid JSON erased known counts: %#v", p.record)
	}
}
