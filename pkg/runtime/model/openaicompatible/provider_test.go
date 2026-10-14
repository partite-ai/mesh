package openaicompatible

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestAConfigNeedsAnHTTPURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://x", "localhost:11434", "http://"} {
		if err := (&ModelProviderConfig{URL: bad}).Validate(); err == nil {
			t.Fatalf("%q should not validate", bad)
		}
	}
	if err := (&ModelProviderConfig{URL: "http://localhost:11434/v1"}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAValidationErrorDoesNotRepeatCredentialsInTheURL(t *testing.T) {
	for _, bad := range []string{"ftp://user:secret@host/v1", "https://user:secret@/v1"} {
		err := (&ModelProviderConfig{URL: bad}).Validate()
		if err == nil {
			t.Fatalf("%q should not validate", bad)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("the error repeats the password: %v", err)
		}
	}
}

func TestListChatModelsReadsTheModelsRouteWithTheToken(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]any{{"id": "llama3", "object": "model"}, {"id": "phi", "object": "model"}},
		})
	}))
	defer srv.Close()

	got, err := ListChatModels(context.Background(), srv.URL+"/v1", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/models" || gotAuth != "Bearer tok" {
		t.Fatalf("path %q auth %q", gotPath, gotAuth)
	}
	if len(got) != 2 || got[0].ID != "llama3" || got[0].DisplayName != "llama3" {
		t.Fatalf("got %+v", got)
	}
}

// The SDK error must not be in the chain. With no HTTP status in the chain,
// isRejection cannot read the 404 as a refusal of the credentials, also
// when Fireworks joins the error with the error of another route.
func TestAMissingModelsRouteIsMarkedAndCarriesNoStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"no such route","type":"invalid_request_error"}}`))
	}))
	defer srv.Close()
	_, err := ListChatModels(context.Background(), srv.URL, "")
	if !errors.Is(err, provider.ErrNoModelListing) {
		t.Fatalf("got %v", err)
	}
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		t.Fatalf("the SDK error is in the chain: %v", err)
	}
	if !strings.Contains(err.Error(), "no such route") {
		t.Fatalf("the server's text is lost: %q", err.Error())
	}
}

func TestARefusedListingIsNotMarkedAsAMissingRoute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad token", http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := ListChatModels(context.Background(), srv.URL, "tok")
	if err == nil || errors.Is(err, provider.ErrNoModelListing) {
		t.Fatalf("got %v", err)
	}
}

func TestEnvironmentCredentialsDoNotReachTheEndpoint(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "env-key")
	t.Setenv("OPENAI_ORG_ID", "env-org")
	t.Setenv("OPENAI_PROJECT_ID", "env-project")
	t.Setenv("OPENAI_BASE_URL", "https://api.openai.com/v1")

	var seen []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			json.NewEncoder(w).Encode(map[string]any{
				"object": "list",
				"data":   []map[string]any{{"id": "llama3", "object": "model"}},
			})
			return
		}
		w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()

	if _, err := ListChatModels(context.Background(), srv.URL+"/v1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ListChatModels(context.Background(), srv.URL+"/v1", "tok"); err != nil {
		t.Fatal(err)
	}
	m := NewChatModel(srv.URL+"/v1", "", false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	if _, err := m.HandleRequest(context.Background(), model.NewRequest()); err != nil {
		t.Fatal(err)
	}

	// Every request reached srv, so the configured base URL won over OPENAI_BASE_URL.
	wantAuth := []string{"", "Bearer tok", ""}
	if len(seen) != len(wantAuth) {
		t.Fatalf("got %d requests, want %d", len(seen), len(wantAuth))
	}
	for i, h := range seen {
		if got := h.Get("Authorization"); got != wantAuth[i] {
			t.Fatalf("request %d: Authorization %q, want %q", i, got, wantAuth[i])
		}
		for _, name := range []string{"OpenAI-Organization", "OpenAI-Project"} {
			if got := h.Get(name); got != "" {
				t.Fatalf("request %d: %s %q came from the environment", i, name, got)
			}
		}
	}
}

func TestTheGenericProviderAcceptsEveryProtocolParameter(t *testing.T) {
	p := genericProvider{}
	if got := p.SupportedParameters(); len(got) != 5 {
		t.Fatalf("got %v", got)
	}
	if err := p.ValidateProfile(&model.ProfileConfig{
		Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort("anything")),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTopKGoesOutAsTheExtensionFieldOnlyWhenAsked(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	profile := &model.ProfileConfig{Model: "m", TopK: optional.Of(7)}
	for _, send := range []bool{true, false} {
		m := NewChatModel(srv.URL, "", send, profile, model.ModelOptions{})
		if _, err := m.HandleRequest(context.Background(), model.NewRequest()); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := bodies[0]["top_k"]; !ok {
		t.Fatal("top_k missing when sendTopK is true")
	}
	if _, ok := bodies[1]["top_k"]; ok {
		t.Fatal("top_k present when sendTopK is false")
	}
}
