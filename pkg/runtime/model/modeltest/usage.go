package modeltest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/trace"
)

// UsageRecorder records the model traces of provider fixtures in memory, and
// counts the calls they make for prices.
type UsageRecorder struct {
	traces       *trace.MemoryProvider
	PricingCalls int
}

func (r *UsageRecorder) CalculateCost(context.Context, model.CostInput) (*model.CostBreakdown, error) {
	r.PricingCalls++
	return &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostUnavailable, Limitations: []string{"catalog_price_missing"}}, nil
}

// Context returns ctx with an agent step started on a new trace in memory,
// which LastModelTrace reads.
func (r *UsageRecorder) Context(ctx context.Context) context.Context {
	r.traces = trace.NewMemoryProvider()
	return trace.AgentStart(trace.WithHopID(trace.WithProvider(ctx, r.traces), "hop"))
}

// LastModelTrace returns the model trace recorded last on the trace Context
// started, or nil if none was.
func (r *UsageRecorder) LastModelTrace() *trace.ModelTraceRecord {
	modelTraces := r.traces.ModelTraces()
	if len(modelTraces) == 0 {
		return nil
	}
	return modelTraces[len(modelTraces)-1]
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
	record := recorder.LastModelTrace()
	if record == nil || recorder.PricingCalls != 0 || record.TokensIn.HasValue() || record.TokensOut.HasValue() || record.TokensTotal.HasValue() || record.CostTotal.HasValue() || record.Metadata.HasValue() {
		t.Fatalf("failed request invented usage: %#v, pricing calls=%d", record, recorder.PricingCalls)
	}
}
