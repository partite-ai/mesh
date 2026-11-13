package openaicompatible

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// A reply with no answer, or one that is not JSON, fails with an error the
// runtime retries.
func TestABrokenReplyIsTransient(t *testing.T) {
	for name, body := range map[string]string{
		"no choices":         `{"id":"x","object":"chat.completion","model":"m","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":0,"total_tokens":1}}`,
		"not json":           `{"id": "broken", "choices": [`,
		"bad tool arguments": `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{nope"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(body))
			}))
			defer srv.Close()
			m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
			_, err := m.HandleRequest(context.Background(), model.NewRequest())
			var merr model.ModelError
			if !errors.As(err, &merr) || !merr.IsTransient() {
				t.Fatalf("err = %v, want a transient model error", err)
			}
		})
	}
}

// A refusal is not retried: asking the same thing again, with the same key,
// gets the same answer.
func TestARefusalIsNotTransient(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write([]byte(`{"error":{"message":"no","type":"invalid_request_error"}}`))
		}))
		m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
		_, err := m.HandleRequest(context.Background(), model.NewRequest())
		srv.Close()
		var merr model.ModelError
		if errors.As(err, &merr) && merr.IsTransient() {
			t.Errorf("status %d is transient, want it to fail the request (err %v)", status, err)
		}
	}
}

// Cerebras puts the reason for a rejection at the top of the body, not under
// "error". The error still says what it is.
func TestARejectionWithoutAnErrorFieldKeepsItsReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"the tools are wrong","type":"invalid_request_error"}`))
	}))
	defer srv.Close()
	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	_, err := m.HandleRequest(context.Background(), model.NewRequest())
	if err == nil || !strings.Contains(err.Error(), "the tools are wrong") {
		t.Fatalf("err = %v, want one with the reason", err)
	}
}

// answerSchema is an output schema with one string field.
type answerSchema struct{}

func (answerSchema) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"answer": map[string]any{"type": "string"}},
		"required":             []any{"answer"},
		"additionalProperties": false,
	}
}

// An answer the model did not finish is an error whatever it holds, with or
// without an output schema, so a tool call cut short is never run and cut
// text is never taken as the answer. Only the token limit wraps
// ErrOutputTokenLimit. Neither is transient, because asking again gets the
// same answer.
func TestAnUnfinishedAnswerIsAnError(t *testing.T) {
	messages := map[string]string{
		"text":      `{"role":"assistant","content":"{\"answer\":\"te"}`,
		"tool call": `{"role":"assistant","content":"","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{\"query\":\"Pa"}}]}`,
	}
	stops := []struct {
		reason     string
		tokenLimit bool
	}{
		{"length", true},
		{"content_filter", false},
	}
	for name, message := range messages {
		for _, stop := range stops {
			for _, schema := range []model.ToolSchema{nil, answerSchema{}} {
				t.Run(name+"/"+stop.reason+"/"+strconv.FormatBool(schema != nil), func(t *testing.T) {
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":` + message + `,"finish_reason":"` + stop.reason + `"}],"usage":{"prompt_tokens":1,"completion_tokens":16,"total_tokens":17}}`))
					}))
					defer srv.Close()
					m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})

					parts, err := m.HandleRequest(context.Background(), &model.Request{OutputSchema: schema})
					var merr model.ModelError
					if err == nil || parts != nil || (errors.As(err, &merr) && merr.IsTransient()) || errors.Is(err, model.ErrOutputTokenLimit) != stop.tokenLimit {
						t.Fatalf("got %#v, %v (%T), want an error that is not transient, token limit = %v", parts, err, err, stop.tokenLimit)
					}
					if !strings.Contains(err.Error(), stop.reason) {
						t.Errorf("error %q does not name the finish reason", err)
					}
				})
			}
		}
	}
}
