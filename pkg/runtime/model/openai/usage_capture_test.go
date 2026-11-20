package openai

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openai/openai-go/option"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/trace"
)

func TestModelUsageCaptureBeforeParsing(t *testing.T) {
	for _, tc := range []struct{ name, status, output string }{
		{"incomplete", "incomplete", `[]`},
		{"malformed_tool", "completed", `[{"type":"function_call","id":"f1","call_id":"c1","name":"f","arguments":"invalid-json"}]`},
		{"malformed_structured", "completed", `[{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"invalid-json"}]}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"id":"r1","model":"returned","status":"` + tc.status + `","output":` + tc.output + `,"usage":{"input_tokens":160,"output_tokens":30,"input_tokens_details":{"cached_tokens":40}}}`))
			}))
			defer srv.Close()
			recorder := &modeltest.UsageRecorder{}
			m := newModel(&model.ProfileConfig{Model: "m"}, model.ModelOptions{ProviderType: model.ProviderTypeOpenAI, CostProvider: recorder}, option.WithAPIKey("k"), option.WithBaseURL(srv.URL))
			ctx := recorder.Context(t.Context())
			request := model.NewRequest()
			if tc.name == "malformed_structured" {
				request.OutputSchema = cityOutputSchema{}
			}
			parts, err := m.HandleRequest(ctx, request)
			if err == nil {
				t.Fatal("expected parse/incomplete error")
			}
			trace.AgentError(ctx, parts, err)
			record := recorder.LastModelTrace()
			if record == nil || record.TokensIn.Value() != 160 || record.TokensOut.Value() != 30 || recorder.PricingCalls != 1 {
				t.Fatalf("usage lost before parse failure: %#v calls=%d", record, recorder.PricingCalls)
			}
		})
	}
}

func TestUnavailableBeforeResponse(t *testing.T) {
	modeltest.CheckUnavailableBeforeResponse(t, func(url string, recorder *modeltest.UsageRecorder) model.Model {
		return newModel(&model.ProfileConfig{Model: "m"}, model.ModelOptions{ProviderType: model.ProviderTypeOpenAI, CostProvider: recorder}, option.WithAPIKey("k"), option.WithBaseURL(url))
	})
}
