package openai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestTheCatalogKeepsChatModelsAndDropsTheRest(t *testing.T) {
	keep := []string{
		"gpt-4.1", "gpt-5", "o3", "o4-mini", "o1-pro", "chatgpt-4o-latest",
		// A fine-tuned model is kept as the model it was tuned from, whatever
		// its suffix says.
		"ft:gpt-4o-2024-08-06:acme::Ab12", "ft:gpt-4.1-2025-04-14:acme:image-tagger:Cd34",
	}
	drop := []string{
		"gpt-4o-realtime-preview", "gpt-4o-audio-preview", "gpt-4o-transcribe", "gpt-4o-mini-tts",
		"gpt-image-1", "gpt-4o-search-preview", "omni-moderation-latest", "text-embedding-3-small",
		"gpt-3.5-turbo-instruct", "dall-e-3", "whisper-1", "babbage-002",
		"ft:babbage-002:acme::Gh78",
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
	models, err := p.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "gpt-4.1" {
		t.Fatalf("got %+v", models)
	}
	if got := models[0].ThinkingDisplays; got == nil || len(got) != 0 {
		t.Fatalf("gpt-4.1 does not reason; displays %#v, want an empty list", got)
	}
	embeds, err := p.ListEmbeddingModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(embeds) != 1 || embeds[0].ID != "text-embedding-3-small" {
		t.Fatalf("got %+v", embeds)
	}
}

func TestAReasoningModelListsBothDisplays(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{
			{"id": "gpt-6", "object": "model"},
		}})
	}))
	defer srv.Close()
	models, err := openAIProvider{baseURL: srv.URL}.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	want := []model.ThinkingDisplay{thinkingDisplaySummarized, thinkingDisplayOmitted}
	if len(models) != 1 || !slices.Equal(models[0].ThinkingDisplays, want) {
		t.Fatalf("got %+v, want displays %v", models, want)
	}
	if models[0].ThinkingTypes != nil {
		t.Fatalf("types %#v, want nil: OpenAI takes no thinkingType", models[0].ThinkingTypes)
	}
}

// A fine-tuned model reasons as the model it was tuned from, so one tuned
// from a model that does not reason refuses a thinking display as its base
// model does.
func TestAFineTunedModelReasonsAsItsBaseModel(t *testing.T) {
	for modelID, want := range map[string]bool{
		"ft:gpt-4o-2024-08-06:acme::Ab12":               false,
		"ft:gpt-4.1-2025-04-14:acme:support:Cd34":       false,
		"ft:o4-mini-2025-04-16:acme::Ef56:ckpt-step-88": true,
	} {
		if got := isReasoningModel(modelID); got != want {
			t.Errorf("isReasoningModel(%q) = %v, want %v", modelID, got, want)
		}
	}

	tuned := &model.ProfileConfig{Model: "ft:gpt-4o-2024-08-06:acme::Ab12", ThinkingDisplay: optional.Of(thinkingDisplaySummarized)}
	if err := (openAIProvider{}).ValidateProfile(tuned); err == nil {
		t.Fatal("a model tuned from gpt-4o accepted a thinking display")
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
	_, err := openAIProvider{}.NewEmbedder(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")},
		&model.EmbeddingProfileConfig{Model: "text-embedding-3-small", Dimensions: 256, TaskType: "RETRIEVAL_DOCUMENT"})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestAnEmbedderNeedsAModelAndPositiveDimensions(t *testing.T) {
	p := openAIProvider{}
	c, secrets := &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}
	if _, err := p.NewEmbedder(context.Background(), c, secrets, &model.EmbeddingProfileConfig{Dimensions: 3}); err == nil {
		t.Fatal("model missing should fail")
	}
	if _, err := p.NewEmbedder(context.Background(), c, secrets, &model.EmbeddingProfileConfig{Model: "e"}); err == nil {
		t.Fatal("zero dimensions should fail")
	}
	if _, err := p.NewEmbedder(context.Background(), c, secrets, &model.EmbeddingProfileConfig{Model: "e", Dimensions: 3}); err != nil {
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
	c, secrets := &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("tok")}
	if _, err := p.ListModels(context.Background(), c, secrets); err != nil {
		t.Fatal(err)
	}
	m, err := p.NewModel(context.Background(), c, secrets, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.HandleRequest(context.Background(), model.NewRequest()); err != nil {
		t.Fatal(err)
	}
	e, err := p.NewEmbedder(context.Background(), c, secrets, &model.EmbeddingProfileConfig{Model: "e", Dimensions: 2})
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

func TestAWrongVectorSizeIsADimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]any{{"object": "embedding", "index": 0, "embedding": []float64{0.1, 0.2}}},
			"model":  "text-embedding-3-small",
			"usage":  map[string]any{"prompt_tokens": 1, "total_tokens": 1},
		})
	}))
	defer srv.Close()
	e, err := openAIProvider{baseURL: srv.URL}.NewEmbedder(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")},
		&model.EmbeddingProfileConfig{Model: "text-embedding-3-small", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Embed(context.Background(), []string{"x"})
	if !errors.Is(err, model.ErrDimensionMismatch) {
		t.Fatalf("got %v", err)
	}
}

// This test spends one listing, two short generations, and one embedding on
// the account of OPENAI_API_KEY. If the key cannot use o4-mini, set
// reasoningModel to a reasoning model that the key can use. The test checks
// that the API rejects temperature on a reasoning model.
func TestProbesAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		t.Skip("OPENAI_API_KEY not set")
	}
	const reasoningModel = "o4-mini"
	ctx := context.Background()
	raw := json.RawMessage(`{}`)
	secrets := provider.GivenSecrets{APIKeySecret: []byte(key)}
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeOpenAI, raw, secrets); err != nil {
		t.Fatalf("good key: %v", err)
	}
	err := provider.ProbeCredentials(ctx, model.ProviderTypeOpenAI, raw, provider.GivenSecrets{APIKeySecret: []byte(key[:len(key)-1] + "0")})
	t.Logf("bad key: %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}

	if err := provider.ProbeModel(ctx, model.ProviderTypeOpenAI, raw, secrets,
		&model.ProfileConfig{Model: "gpt-4.1-mini", MaxTokens: optional.Of(16)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeOpenAI, raw, secrets,
		&model.ProfileConfig{Model: reasoningModel, Temperature: optional.Of(0.5)})
	t.Logf("temperature on a reasoning model: %v", err)
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("temperature on a reasoning model: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeOpenAI, raw, secrets, &model.ProfileConfig{Model: "no-such-model"})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("unknown model: %v", err)
	}

	err = provider.ProbeEmbedder(ctx, model.ProviderTypeOpenAI, raw, secrets,
		&model.EmbeddingProfileConfig{Model: "text-embedding-3-small", Dimensions: 7})
	t.Logf("wrong dimensions: %v", err)
	if !errors.Is(err, provider.ErrProbeFailed) || !errors.Is(err, model.ErrDimensionMismatch) {
		t.Fatalf("wrong dimensions: %v", err)
	}
}
