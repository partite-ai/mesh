package google

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/trace"
	"google.golang.org/genai"
)

func TestModelUsageCaptureBeforeParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"modelVersion":"returned","candidates":[{"finishReason":"MAX_TOKENS","content":{"role":"model","parts":[{"text":"truncated"}]}}],"usageMetadata":{"promptTokenCount":160,"candidatesTokenCount":20,"thoughtsTokenCount":10}}`))
	}))
	defer srv.Close()
	client, err := genai.NewClient(t.Context(), &genai.ClientConfig{Backend: genai.BackendGeminiAPI, APIKey: "k", HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	client, err = wrapUsageClient(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	recorder := &modeltest.UsageRecorder{}
	m := &GoogleModel{client: client, conf: &model.ProfileConfig{Model: "m"}, options: model.ModelOptions{ProviderType: model.ProviderTypeGoogleGenAI, CostProvider: recorder}}
	ctx := recorder.Context(t.Context())
	parts, err := m.HandleRequest(ctx, model.NewRequest())
	if err == nil {
		t.Fatal("expected truncated-answer error")
	}
	trace.AgentError(ctx, parts, err)
	if recorder.Record == nil || recorder.Record.TokensIn.Value() != 160 || recorder.Record.TokensOut.Value() != 30 || recorder.Record.TokensTotal.Value() != 190 || recorder.PricingCalls != 1 {
		t.Fatalf("Gemini usage lost before candidate parsing: %#v", recorder.Record)
	}
}

func TestUnavailableBeforeResponse(t *testing.T) {
	modeltest.CheckUnavailableBeforeResponse(t, func(url string, recorder *modeltest.UsageRecorder) model.Model {
		client, err := genai.NewClient(t.Context(), &genai.ClientConfig{Backend: genai.BackendGeminiAPI, APIKey: "k", HTTPOptions: genai.HTTPOptions{BaseURL: url}})
		if err != nil {
			t.Fatal(err)
		}
		client, err = wrapUsageClient(t.Context(), client)
		if err != nil {
			t.Fatal(err)
		}
		return &GoogleModel{client: client, conf: &model.ProfileConfig{Model: "m"}, options: model.ModelOptions{ProviderType: model.ProviderTypeGoogleGenAI, CostProvider: recorder}}
	})
}
