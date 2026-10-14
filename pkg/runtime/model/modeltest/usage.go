package modeltest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	store "github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

// UsageRecorder captures the actual trace submission made by provider fixtures.
type UsageRecorder struct {
	trace.TraceRemote
	Record       *trace.ModelTraceRecord
	PricingCalls int
}

func (r *UsageRecorder) CreateTraceMessage(context.Context, trace.EncodedTraceHopID, store.TraceRole, serializable.Value, bool, optional.Optional[string]) (trace.EncodedTraceMessageID, error) {
	return "message", nil
}
func (r *UsageRecorder) CreateModelTrace(_ context.Context, record *trace.ModelTraceRecord) error {
	r.Record = record
	return nil
}
func (r *UsageRecorder) CalculateCost(context.Context, model.CostInput) (*model.CostBreakdown, error) {
	r.PricingCalls++
	return &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostUnavailable, Limitations: []string{"catalog_price_missing"}}, nil
}
func (r *UsageRecorder) Context(ctx context.Context) context.Context {
	return trace.AgentStart(trace.WithHopID(trace.WithProvider(ctx, trace.NewRemoteProvider(r)), "hop"))
}

// CheckUnavailableBeforeResponse verifies that a failed HTTP request does not
// create known-zero usage or call pricing without usable response evidence.
func CheckUnavailableBeforeResponse(t *testing.T, factory func(string, *UsageRecorder) model.Model) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"fixture error","code":400}}`))
	}))
	defer server.Close()
	recorder := &UsageRecorder{}
	m := factory(server.URL, recorder)
	ctx := recorder.Context(t.Context())
	parts, err := m.HandleRequest(ctx, model.NewRequest())
	if err == nil {
		t.Fatal("expected request error")
	}
	trace.AgentError(ctx, parts, err)
	if recorder.Record == nil || recorder.PricingCalls != 0 || recorder.Record.TokensIn.HasValue() || recorder.Record.TokensOut.HasValue() || recorder.Record.TokensTotal.HasValue() || recorder.Record.CostTotal.HasValue() || recorder.Record.Metadata.HasValue() {
		t.Fatalf("failed request invented usage: %#v, pricing calls=%d", recorder.Record, recorder.PricingCalls)
	}
}
