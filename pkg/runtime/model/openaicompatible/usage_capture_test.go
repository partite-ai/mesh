package openaicompatible

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/trace"
)

func TestModelUsageCaptureBeforeParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"c1","model":"returned","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"invalid-json"}}]}}],"usage":{"prompt_tokens":160,"completion_tokens":30,"prompt_tokens_details":{"cached_tokens":40}}}`))
	}))
	defer srv.Close()
	recorder := &modeltest.UsageRecorder{}
	m := NewChatModel(srv.URL, "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{ProviderType: model.ProviderTypeFireworks, CostProvider: recorder})
	ctx := recorder.Context(t.Context())
	parts, err := m.HandleRequest(ctx, model.NewRequest())
	if err == nil {
		t.Fatal("expected tool parse error")
	}
	trace.AgentError(ctx, parts, err)
	record := recorder.LastModelTrace()
	if record == nil || record.TokensIn.Value() != 160 || record.TokensTotal.Value() != 190 || recorder.PricingCalls != 1 {
		t.Fatalf("usage lost before malformed tool: %#v calls=%d", record, recorder.PricingCalls)
	}
}

func TestUnavailableBeforeResponse(t *testing.T) {
	modeltest.CheckUnavailableBeforeResponse(t, func(url string, recorder *modeltest.UsageRecorder) model.Model {
		return NewChatModel(url, "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{ProviderType: model.ProviderTypeFireworks, CostProvider: recorder})
	})
}
