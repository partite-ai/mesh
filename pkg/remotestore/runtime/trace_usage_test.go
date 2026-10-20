package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	tracesvc "github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

func TestRemoteModelUsageParity(t *testing.T) {
	var got remotestore.CreateModelTraceRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/remotestore/trace/models" {
			t.Error("wrong trace endpoint", r.URL.Path)
		}
		got = remotestore.CreateModelTraceRequest{}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL + "/remotestore/trace/")
	client := NewTraceRemoteClient(base, "prt_ak_ID_secret")
	record := &tracesvc.ModelTraceRecord{TraceMessageID: "message", ProviderType: model.ProviderTypeCerebras, TokensIn: optional.Of(160), TokensOut: optional.Of(30), TokensTotal: optional.Of(190), TokensUncachedIn: optional.Of(100), TokensCacheRead: optional.Of(40), TokensCacheWrite: optional.Of(20), TokensReasoning: optional.Of(10), CostTotal: optional.Of(0.0), Metadata: optional.Of(json.RawMessage(`{"version":1}`)), CostBreakdown: optional.Of(json.RawMessage(`{"version":1,"currency":"USD","status":"complete","total_usd":0}`))}
	if err := client.CreateModelTrace(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	if got.ProviderType != "cerebras" || got.TraceMessageID != "message" || got.TokensIn.Value() != 160 || got.TokensTotal == nil || *got.TokensTotal != 190 || got.CostTotal == nil || *got.CostTotal != 0 || string(got.Metadata) != `{"version":1}` {
		t.Fatalf("transport lost snapshot fields: %#v", got)
	}
	if err := client.CreateModelTrace(t.Context(), &tracesvc.ModelTraceRecord{TraceMessageID: "failed"}); err != nil {
		t.Fatal(err)
	}
	if got.TokensTotal != nil || got.CostTotal != nil || len(got.Metadata) != 0 {
		t.Fatal("omitted fields became zero")
	}
}
