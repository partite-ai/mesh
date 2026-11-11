package trace_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	tracesvc "github.com/partite-ai/mesh/pkg/trace"
)

func TestLocalAndRemoteTraceUsagePersistenceParity(t *testing.T) {
	db := setup(t)
	ids := createTraces(t, db, 1, 1, 1)
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		request, err := trace.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{TraceID: ids[0], ConversationRequestID: "usage-provider"})
		if err != nil {
			return struct{}{}, err
		}
		hop, err := trace.NewTraceHopQueries(db).CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: request.ID, LinkID: "link", ActionID: "action"})
		if err != nil {
			return struct{}{}, err
		}
		for _, provider := range []tracesvc.Provider{tracesvc.NewDBProvider(db, tracesvc.NewMeshSnapshotLoader(db)), tracesvc.NewRemoteProvider(tracesvc.NewDBTraceRemote(db, tracesvc.NewMeshSnapshotLoader(db)))} {
			agentCtx := tracesvc.AgentStart(tracesvc.WithHopID(tracesvc.WithProvider(ctx, provider), tracesvc.EncodedTraceHopID(hop.ID.ExternalRepresentation())))
			tracesvc.SetModelConfig(agentCtx, model.ProviderTypeFireworks, map[string]any{"model": "m"})
			input, output, total, uncached, read, write, reasoning := int64(160), int64(30), int64(190), int64(100), int64(40), int64(20), int64(10)
			cost := .1
			snapshot := model.ModelUsage{ModelName: "returned", Usage: model.Usage{InputTokens: &input, OutputTokens: &output, TotalTokens: &total, UncachedInputTokens: &uncached, CacheReadTokens: &read, CacheWriteTokens: &write, ReasoningTokens: &reasoning}, RawUsage: json.RawMessage(`{ "original": true }`), Metadata: model.ResponseMetadata{Version: 1, RequestedModel: "m", ReturnedModel: "returned", UsageComplete: true}, Cost: &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostComplete, Source: "modelcatalog.LookupCosts", PricingModelID: "m", KnownSubtotalUSD: .1, TotalUSD: &cost, Components: []model.CostComponent{{Kind: "input", Tokens: 160, USDPerToken: .1 / 160, AmountUSD: .1}}}}
			tracesvc.SetModelUsage(agentCtx, snapshot)
			input, cost = 999, 999 // persistence must use the submitted snapshot
			tracesvc.AgentError(agentCtx, nil, context.Canceled)
		}
		messages, err := trace.NewTraceMessageQueries(db).FindByHopID(ctx, hop.ID)
		if err != nil {
			return struct{}{}, err
		}
		if len(messages) != 2 {
			t.Fatalf("messages=%d, want 2", len(messages))
		}
		var stored []*trace.TraceModel
		for _, message := range messages {
			got, err := trace.NewTraceModelQueries(db).FindByTraceMessageID(ctx, message.ID)
			if err != nil {
				return struct{}{}, err
			}
			if got.ProviderType != model.ProviderTypeFireworks || got.TokensIn.Value() != 160 || got.TokensOut.Value() != 30 || got.TokensTotal.Value() != 190 || got.TokensUncachedIn.Value() != 100 || got.TokensCacheRead.Value() != 40 || got.TokensCacheWrite.Value() != 20 || got.TokensReasoning.Value() != 10 || got.CostTotal.Value() != .1 || string(got.Usage.Value()) != `{ "original": true }` {
				t.Fatalf("persisted usage differs: %#v", got)
			}
			stored = append(stored, got)
		}
		if string(stored[0].Metadata.Value()) != string(stored[1].Metadata.Value()) || string(stored[0].CostBreakdown.Value()) != string(stored[1].CostBreakdown.Value()) {
			t.Fatal("local/remote snapshots differ")
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
