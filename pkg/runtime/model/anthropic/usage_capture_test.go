package anthropic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

func TestModelUsageCaptureBeforeParsing(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint(partial), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "event: message_start\ndata: "+`{"type":"message_start","message":{"id":"m1","role":"assistant","type":"message","model":"returned","content":[],"usage":{"input_tokens":100,"cache_read_input_tokens":40,"cache_creation_input_tokens":20,"output_tokens":1}}}`+"\n\n")
				if partial {
					fmt.Fprint(w, "event: error\ndata: "+`{"type":"error","error":{"type":"overloaded_error","message":"interrupted"}}`+"\n\n")
					return
				}
				fmt.Fprint(w, "event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"refusal"},"usage":{"output_tokens":30}}`+"\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			}))
			defer srv.Close()
			recorder := &modeltest.UsageRecorder{}
			m := newModel(&ModelProviderConfig{ApiKey: "k"}, &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(10)}, model.ModelOptions{ProviderType: model.ProviderTypeAnthropic, CostProvider: recorder}, option.WithBaseURL(srv.URL), option.WithMaxRetries(0))
			ctx := recorder.Context(t.Context())
			request := model.NewRequest()
			request.OutputSchema = citySchema{}
			parts, err := m.HandleRequest(ctx, request)
			if err == nil {
				t.Fatal("expected refusal/stream error")
			}
			trace.AgentError(ctx, parts, err)
			if recorder.Record == nil || recorder.Record.TokensIn.Value() != 160 || recorder.PricingCalls != 1 {
				t.Fatalf("usage lost on refused/interrupted stream: %#v", recorder.Record)
			}
			var metadata model.ResponseMetadata
			if err := json.Unmarshal(recorder.Record.Metadata.Value(), &metadata); err != nil {
				t.Fatal(err)
			}
			if metadata.RequestedModel != "m" {
				t.Fatalf("RequestedModel = %q, want m", metadata.RequestedModel)
			}
			if metadata.UsageComplete == partial || (partial && recorder.Record.TokensOut.HasValue()) || (!partial && recorder.Record.TokensOut.Value() != 30) {
				t.Fatal("stream finality lost")
			}
		})
	}
}

func TestUnavailableBeforeResponse(t *testing.T) {
	modeltest.CheckUnavailableBeforeResponse(t, func(url string, recorder *modeltest.UsageRecorder) model.Model {
		return newModel(&ModelProviderConfig{ApiKey: "k"}, &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(10)}, model.ModelOptions{ProviderType: model.ProviderTypeAnthropic, CostProvider: recorder}, option.WithBaseURL(url), option.WithMaxRetries(0))
	})
}
