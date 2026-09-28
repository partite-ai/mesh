package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func TestTheCatalogKeepsChatModelsAndDropsTheRest(t *testing.T) {
	keep := []string{"gpt-4.1", "gpt-5", "o3", "o4-mini", "o1-pro", "chatgpt-4o-latest"}
	drop := []string{
		"gpt-4o-realtime-preview", "gpt-4o-audio-preview", "gpt-4o-transcribe", "gpt-4o-mini-tts",
		"gpt-image-1", "gpt-4o-search-preview", "omni-moderation-latest", "text-embedding-3-small",
		"gpt-3.5-turbo-instruct", "dall-e-3", "whisper-1", "babbage-002",
	}
	for _, id := range keep {
		if !isChatModel(id) {
			t.Fatalf("%s should be kept", id)
		}
	}
	for _, id := range drop {
		if isChatModel(id) {
			t.Fatalf("%s should be dropped", id)
		}
	}
	if !isEmbeddingModel("text-embedding-3-large") || isEmbeddingModel("gpt-4.1") {
		t.Fatal("embedding filter wrong")
	}
}

func TestListModelsAppliesTheCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{
			{"id": "gpt-4.1", "object": "model"},
			{"id": "text-embedding-3-small", "object": "model"},
			{"id": "whisper-1", "object": "model"},
		}})
	}))
	defer srv.Close()
	p := openAIProvider{baseURL: srv.URL}
	models, err := p.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "gpt-4.1" {
		t.Fatalf("got %+v", models)
	}
	embeds, err := p.ListEmbeddingModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if len(embeds) != 1 || embeds[0].ID != "text-embedding-3-small" {
		t.Fatalf("got %+v", embeds)
	}
}

func TestReasoningEffortIsCheckedAgainstTheAcceptedSet(t *testing.T) {
	p := openAIProvider{}
	for _, ok := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort(ok))}); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
	if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort("adaptive"))}); err == nil {
		t.Fatal("adaptive should be rejected")
	}
}

func TestAnEmbedderRejectsATaskType(t *testing.T) {
	_, err := openAIProvider{}.NewEmbedder(context.Background(), &ModelProviderConfig{ApiKey: "k"},
		&model.EmbeddingProfileConfig{Model: "text-embedding-3-small", Dimensions: 256, TaskType: "RETRIEVAL_DOCUMENT"})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestAnEmbedderNeedsAModelAndPositiveDimensions(t *testing.T) {
	p := openAIProvider{}
	c := &ModelProviderConfig{ApiKey: "k"}
	if _, err := p.NewEmbedder(context.Background(), c, &model.EmbeddingProfileConfig{Dimensions: 3}); err == nil {
		t.Fatal("model missing should fail")
	}
	if _, err := p.NewEmbedder(context.Background(), c, &model.EmbeddingProfileConfig{Model: "e"}); err == nil {
		t.Fatal("zero dimensions should fail")
	}
	if _, err := p.NewEmbedder(context.Background(), c, &model.EmbeddingProfileConfig{Model: "e", Dimensions: 3}); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironmentSettingsDoNotReachTheAPI(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "env-key")
	t.Setenv("OPENAI_ORG_ID", "env-org")
	t.Setenv("OPENAI_PROJECT_ID", "env-project")
	t.Setenv("OPENAI_BASE_URL", "https://api.openai.com/v1")

	var seen []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models":
			w.Write([]byte(`{"object":"list","data":[{"id":"gpt-4.1","object":"model"}]}`))
		case "/responses":
			w.Write([]byte(`{"id":"r","object":"response","model":"m","output":[{"type":"message","id":"msg","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hi","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
		case "/embeddings":
			w.Write([]byte(`{"object":"list","model":"e","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`))
		default:
			http.Error(w, r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := openAIProvider{baseURL: srv.URL}
	c := &ModelProviderConfig{ApiKey: "tok"}
	if _, err := p.ListModels(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	m, err := p.NewModel(context.Background(), c, &model.ProfileConfig{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.HandleRequest(context.Background(), model.NewRequest()); err != nil {
		t.Fatal(err)
	}
	e, err := p.NewEmbedder(context.Background(), c, &model.EmbeddingProfileConfig{Model: "e", Dimensions: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatal(err)
	}

	// Every request reached srv, so the provider's base URL won over OPENAI_BASE_URL.
	if len(seen) != 3 {
		t.Fatalf("got %d requests, want 3", len(seen))
	}
	for i, h := range seen {
		if got := h.Get("Authorization"); got != "Bearer tok" {
			t.Fatalf("request %d: Authorization %q, want the configured key", i, got)
		}
		for _, name := range []string{"OpenAI-Organization", "OpenAI-Project"} {
			if got := h.Get(name); got != "" {
				t.Fatalf("request %d: %s %q came from the environment", i, name, got)
			}
		}
	}
}
