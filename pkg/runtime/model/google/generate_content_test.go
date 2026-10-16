package google

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func modelAt(t *testing.T, url string, conf *model.ProfileConfig) *GoogleModel {
	t.Helper()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		Backend:     genai.BackendGeminiAPI,
		APIKey:      "k",
		HTTPOptions: genai.HTTPOptions{BaseURL: url},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &GoogleModel{client: client, conf: conf}
}

func recordedModel(t *testing.T, response string, conf *model.ProfileConfig) (*GoogleModel, *modeltest.RequestRecorder) {
	t.Helper()
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: response}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	return modelAt(t, srv.URL, conf), rec
}

func ask(m *GoogleModel, parts ...model.MessagePart) ([]model.ModelResponsePart, error) {
	if len(parts) == 0 {
		parts = []model.MessagePart{model.NewUserMessagePart(serializable.VString("hi"))}
	}
	return m.HandleRequest(context.Background(), model.NewRequest(parts...))
}

// A request without tools sends no tools and no tool config. A request with
// tools sends them with function calling on auto.
func TestToolsAreSentOnlyWhenThereAreSome(t *testing.T) {
	m, rec := recordedModel(t, toolCallResponse, &model.ProfileConfig{Model: "gemini-3.8-flash"})
	if _, err := ask(m); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["tools"]; ok {
		t.Errorf("tools sent without tools: %s", rec.LastBody())
	}
	if _, ok := body["toolConfig"]; ok {
		t.Errorf("toolConfig sent without tools: %s", rec.LastBody())
	}

	tool := model.NewToolDefinitionPart("lookup", "look it up", nil)
	if _, err := ask(m, tool, model.NewUserMessagePart(serializable.VString("hi"))); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rec.LastBody()), `"functionDeclarations"`) || !strings.Contains(string(rec.LastBody()), `"AUTO"`) {
		t.Errorf("tools not sent: %s", rec.LastBody())
	}
}

func TestResponsesThatDidNotFinishAreErrors(t *testing.T) {
	for name, c := range map[string]struct{ response, want string }{
		"blocked prompt": {`{"promptFeedback":{"blockReason":"SAFETY"}}`, "blocked the prompt: SAFETY"},
		"no candidate":   {`{}`, "no answer"},
		"safety":         {`{"candidates":[{"finishReason":"SAFETY"}]}`, "SAFETY"},
		"max tokens":     {`{"candidates":[{"content":{"role":"model","parts":[{"text":"half"}]},"finishReason":"MAX_TOKENS"}]}`, "MAX_TOKENS"},
		"malformed call": {`{"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"MALFORMED_FUNCTION_CALL"}]}`, "MALFORMED_FUNCTION_CALL"},
		"no content":     {`{"candidates":[{"finishReason":"STOP"}]}`, "empty answer"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := recordedModel(t, c.response, &model.ProfileConfig{Model: "gemini-3.8-flash"})
			_, err := ask(m)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one containing %q", err, c.want)
			}
		})
	}
}

func TestAnAnswerCutAtTheTokenLimitIsAnOutputTokenLimitError(t *testing.T) {
	m, _ := recordedModel(t, `{"candidates":[{"content":{"role":"model","parts":[{"text":"half"}]},"finishReason":"MAX_TOKENS"}]}`, &model.ProfileConfig{Model: "gemini-3.8-flash"})
	if _, err := ask(m); !errors.Is(err, model.ErrOutputTokenLimit) {
		t.Fatalf("err = %v, want model.ErrOutputTokenLimit", err)
	}
}

func TestThinkingConfig(t *testing.T) {
	m, rec := recordedModel(t, toolCallResponse, &model.ProfileConfig{
		Model:           "gemini-3.8-flash",
		ReasoningEffort: optional.Of(model.ReasoningEffort("high")),
		ThinkingDisplay: optional.Of(thinkingDisplaySummarized),
	})
	if _, err := ask(m); err != nil {
		t.Fatal(err)
	}
	var body struct {
		GenerationConfig struct {
			ThinkingConfig map[string]any `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	got := body.GenerationConfig.ThinkingConfig
	if got["thinkingLevel"] != "HIGH" || got["includeThoughts"] != true || got["thinkingBudget"] != nil {
		t.Errorf("thinkingConfig = %v", got)
	}

	if config := thinkingConfig(&model.ProfileConfig{Model: "gemini-3.8-flash"}); config != nil {
		t.Errorf("a profile without thinking settings sent %+v", config)
	}
}

func TestOutputTokensCountTheThinking(t *testing.T) {
	usage := &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 10, CandidatesTokenCount: 5, ThoughtsTokenCount: 20}
	if got := outputTokens(usage); got != 25 {
		t.Errorf("output tokens = %d, want 25", got)
	}
}

func TestARateLimitCarriesTheRetryDelay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"30s"}]}}`))
	}))
	defer srv.Close()
	m := modelAt(t, srv.URL, &model.ProfileConfig{Model: "gemini-3.8-flash"})
	start := time.Now()
	_, err := ask(m)
	var limited *model.RateLimitError
	if !errors.As(err, &limited) {
		t.Fatalf("err = %v, want a rate limit error", err)
	}
	if wait := limited.RetryAt().Sub(start); wait < 29*time.Second || wait > 31*time.Second {
		t.Errorf("retry in %s, want 30s", wait)
	}
}

// A tool result whose call is not in the history cannot name its function.
func TestAToolResultWithoutItsCallIsAnError(t *testing.T) {
	m, _ := recordedModel(t, toolCallResponse, &model.ProfileConfig{Model: "gemini-3.8-flash"})
	_, err := ask(m,
		model.NewUserMessagePart(serializable.VString("hi")),
		model.NewToolOutputPart("call_missing", []serializable.Value{serializable.VString("rows")}, false))
	if err == nil || !strings.Contains(err.Error(), "call_missing") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateProfile(t *testing.T) {
	for _, c := range []struct {
		name    string
		profile model.ProfileConfig
		wantErr string
	}{
		{"effort on 3.8", model.ProfileConfig{Model: "gemini-3.8-flash", ReasoningEffort: optional.Of(model.ReasoningEffort("high"))}, ""},
		{"minimal on 3.8", model.ProfileConfig{Model: "gemini-3.8-flash", ReasoningEffort: optional.Of(model.ReasoningEffort("minimal"))}, "minimal"},
		{"minimal on 3.1", model.ProfileConfig{Model: "gemini-3.1-flash-lite", ReasoningEffort: optional.Of(model.ReasoningEffort("minimal"))}, ""},
		{"effort on 2.5", model.ProfileConfig{Model: "gemini-2.5-pro", ReasoningEffort: optional.Of(model.ReasoningEffort("high"))}, "Gemini 3 or later"},
		{"budget on 2.5", model.ProfileConfig{Model: "gemini-2.5-pro", ThinkingBudgetTokens: optional.Of(1024)}, ""},
		{"budget on 3.5", model.ProfileConfig{Model: "gemini-3.5-flash", ThinkingBudgetTokens: optional.Of(1024)}, "thinkingBudgetTokens"},
		{"budget and effort", model.ProfileConfig{Model: "gemini-3-flash-preview", ThinkingBudgetTokens: optional.Of(1024), ReasoningEffort: optional.Of(model.ReasoningEffort("low"))}, "not both"},
		{"temperature on 3.8", model.ProfileConfig{Model: "gemini-3.8-flash", Temperature: optional.Of(0.5)}, "temperature"},
		{"temperature on 3.1", model.ProfileConfig{Model: "gemini-3.1-pro-preview", Temperature: optional.Of(1.0)}, ""},
		{"updates", model.ProfileConfig{Model: "gemini-3.8-flash", ThinkingDisplay: optional.Of(model.ThinkingDisplay("updates"))}, "thinkingDisplay"},
		{"effort xhigh", model.ProfileConfig{Model: "gemini-3.8-flash", ReasoningEffort: optional.Of(model.ReasoningEffort("xhigh"))}, "reasoningEffort"},
		{"another family", model.ProfileConfig{Model: "gemma-4", Temperature: optional.Of(0.5)}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := googleProvider{}.ValidateProfile(&c.profile)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, c.wantErr)
			}
		})
	}
}

// A server error is a provider error, which the caller may retry.
func TestAServerErrorIsAProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":{"code":503,"message":"overloaded","status":"UNAVAILABLE"}}`))
	}))
	defer srv.Close()
	_, err := ask(modelAt(t, srv.URL, &model.ProfileConfig{Model: "gemini-3.8-flash"}))
	var providerErr *model.ProviderError
	if !errors.As(err, &providerErr) {
		t.Fatalf("err = %v, want a provider error", err)
	}
	if err := translateEmbeddingError(genai.APIError{Code: http.StatusTooManyRequests}); !errors.As(err, &providerErr) {
		t.Errorf("embedding rate limit = %v, want a provider error", err)
	}
}
