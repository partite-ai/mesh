package openaicompatible

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
