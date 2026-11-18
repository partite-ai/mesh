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
	for _, bad := range []string{"ftp://user:secret@host/v1", "https://user:secret@/v1", "https://user:secret@host/v1"} {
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

	got, err := ListChatModels(context.Background(), srv.URL+"/v1", "tok", nil)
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
	_, err := ListChatModels(context.Background(), srv.URL, "", nil)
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
	_, err := ListChatModels(context.Background(), srv.URL, "tok", nil)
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

	if _, err := ListChatModels(context.Background(), srv.URL+"/v1", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ListChatModels(context.Background(), srv.URL+"/v1", "tok", nil); err != nil {
		t.Fatal(err)
	}
	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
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
		m := NewChatModel(srv.URL, "", nil, send, profile, model.ModelOptions{})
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

// parallel_tool_calls is sent only with tools, because OpenAI refuses it on a
// request without them.
func TestParallelToolCallsGoOutOnlyWithTools(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	m := NewChatModel(srv.URL, "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	for _, req := range []*model.Request{model.NewRequest(), model.NewRequest(model.NewToolDefinitionPart("search", "Search.", nil))} {
		if _, err := m.HandleRequest(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := bodies[0]["parallel_tool_calls"]; ok {
		t.Error("parallel_tool_calls sent on a request without tools")
	}
	if got := bodies[1]["parallel_tool_calls"]; got != true {
		t.Errorf("parallel_tool_calls = %v on a request with a tool, want true", got)
	}
}

// modelsTransport answers every request with a model list, in memory, and
// counts the requests and keeps the last Authorization header.
type modelsTransport struct {
	requests      int
	authorization string
}

func (m *modelsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.requests++
	m.authorization = r.Header.Get("Authorization")
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json")
	_, _ = recorder.WriteString(`{"object":"list","data":[{"id":"m1","object":"model"}]}`)
	return recorder.Result(), nil
}

// The user chooses the URL, so requests to it are made with the client the
// registry was given, which can keep them away from internal addresses.
func TestTheRegistryEndpointClientMakesTheRequests(t *testing.T) {
	r := provider.NewRegistry()
	provider.RegisterIn(r, genericProvider{})
	transport := &modelsTransport{}
	r.UseEndpointClient(&http.Client{Transport: transport})

	listed, err := r.ListModels(context.Background(), model.ProviderTypeOpenAICompatible, json.RawMessage(`{"url":"https://models.example.com/v1"}`), provider.GivenSecrets{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != "m1" || transport.requests != 1 {
		t.Errorf("listed %+v after %d requests through the client, want m1 after 1", listed, transport.requests)
	}
}

// The token is optional: with none set, the provider sends no Authorization
// header.
func TestTheProviderSendsItsTokenOnlyWhenOneIsSet(t *testing.T) {
	r := provider.NewRegistry()
	provider.RegisterIn(r, genericProvider{})
	transport := &modelsTransport{}
	r.UseEndpointClient(&http.Client{Transport: transport})
	config := json.RawMessage(`{"url":"https://models.example.com/v1"}`)

	if _, err := r.ListModels(context.Background(), model.ProviderTypeOpenAICompatible, config, provider.GivenSecrets{APITokenSecret: []byte("tok")}); err != nil {
		t.Fatal(err)
	}
	if transport.authorization != "Bearer tok" {
		t.Errorf("with a token, sent Authorization %q, want Bearer tok", transport.authorization)
	}
	if _, err := r.ListModels(context.Background(), model.ProviderTypeOpenAICompatible, config, provider.GivenSecrets{}); err != nil {
		t.Fatal(err)
	}
	if transport.authorization != "" {
		t.Errorf("with no token, sent Authorization %q, want none", transport.authorization)
	}
}

// The endpoint is whatever the config names, so a response it sends is
// limited: a listing larger than the limit fails rather than being held.
func TestAnOversizedResponseFailsTheListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"` + strings.Repeat("x", maxResponseBytes) + `","object":"model"}]}`))
	}))
	defer srv.Close()
	if models, err := ListChatModels(context.Background(), srv.URL, "", nil); err == nil {
		t.Fatalf("listed %d models from a response over the limit, want an error", len(models))
	}
}
