package google

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestTheGeminiAPIMustBeSet(t *testing.T) {
	if err := (&ModelProviderConfig{}).Validate(); err == nil {
		t.Fatal("a config with no Gemini API should not validate")
	}
	if err := (&ModelProviderConfig{Gemini: &GeminiApiConfig{}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAProviderWithNoGeminiKeyIsRefused(t *testing.T) {
	_, err := googleProvider{}.ListModels(context.Background(), &ModelProviderConfig{Gemini: &GeminiApiConfig{}}, provider.GivenSecrets{})
	if !errors.Is(err, credential.ErrNotFound) || !strings.Contains(err.Error(), "gemini.apiKey is not set") {
		t.Fatalf("got %v, want gemini.apiKey not set", err)
	}
}

func TestListingAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Skip("GEMINI_API_KEY not set")
	}
	c := &ModelProviderConfig{Gemini: &GeminiApiConfig{}}
	secrets := provider.GivenSecrets{GeminiAPIKeySecret: []byte(key)}
	models, err := googleProvider{}.ListModels(context.Background(), c, secrets)
	if err != nil {
		t.Fatal(err)
	}
	embeds, err := googleProvider{}.ListEmbeddingModels(context.Background(), c, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) == 0 || len(embeds) == 0 || models[0].DisplayName == "" {
		t.Fatalf("models %d embeds %d", len(models), len(embeds))
	}
	thinking := 0
	for _, m := range models {
		if len(m.ID) > 7 && m.ID[:7] == "models/" {
			t.Fatalf("id keeps the models/ prefix: %s", m.ID)
		}
		if len(m.ThinkingDisplays) > 0 {
			thinking++
		}
	}
	// The thinking field decides the displays; a listing where no model
	// sets it means the API stopped writing it.
	if thinking == 0 {
		t.Fatal("no model in the listing reports thinking")
	}
}

// newClient has no base URL option, so the test builds the embedder directly
// with a client that HTTPOptions points at a test server.
func TestAWrongGoogleVectorSizeIsADimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"embeddings": []map[string]any{{"values": []float64{0.1, 0.2}}},
		})
	}))
	defer srv.Close()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		Backend:     genai.BackendGeminiAPI,
		APIKey:      "k",
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &GoogleEmbedder{client: client, conf: &model.EmbeddingProfileConfig{Model: "gemini-embedding-001", Dimensions: 3}}
	_, err = e.Embed(context.Background(), []string{"x"})
	if !errors.Is(err, model.ErrDimensionMismatch) {
		t.Fatalf("got %v", err)
	}
}

// Google answers an invalid key with a 400 or a 401. isRejection reads both
// as a rejection.
func TestProbesAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Skip("GEMINI_API_KEY not set")
	}
	ctx := context.Background()
	raw, _ := json.Marshal(&ModelProviderConfig{Gemini: &GeminiApiConfig{}})
	secrets := provider.GivenSecrets{GeminiAPIKeySecret: []byte(key)}
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeGoogleGenAI, raw, secrets); err != nil {
		t.Fatalf("good key: %v", err)
	}
	err := provider.ProbeCredentials(ctx, model.ProviderTypeGoogleGenAI, raw, provider.GivenSecrets{GeminiAPIKeySecret: []byte(key[:len(key)-1] + "0")})
	t.Logf("bad key (expect a 400 or 401): %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}
	if err := provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw, secrets,
		// Low effort keeps the thinking short, so the answer fits in maxTokens
		// and comes back inside the probe's timeout.
		&model.ProfileConfig{Model: "gemini-3.8-flash", MaxTokens: optional.Of(1024),
			ReasoningEffort: optional.Of(model.ReasoningEffortLow)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw, secrets, &model.ProfileConfig{Model: "no-such-model"})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("unknown model: %v", err)
	}
}

func chatModel(id string) *genai.Model {
	return &genai.Model{Name: "models/" + id, DisplayName: id, SupportedActions: []string{"generateContent"}, TopK: 64}
}

func TestTheChatListingDropsAnIDWithAMarker(t *testing.T) {
	for _, id := range []string{
		"gemini-2.5-flash-preview-tts",
		"gemini-2.5-flash-image",
		"gemini-2.5-flash-native-audio-latest",
		"gemini-3.8-live",
		"gemini-3.5-transcribe",
		"lyria-3-pro-preview",
	} {
		if _, kept := providerModel(chatModel(id), chatAction); kept {
			t.Errorf("%s is kept", id)
		}
	}
}

func TestTheChatListingKeepsAChatModel(t *testing.T) {
	got, kept := providerModel(chatModel("gemini-2.5-pro"), chatAction)
	if !kept || got.ID != "gemini-2.5-pro" || got.DisplayName != "gemini-2.5-pro" {
		t.Fatalf("got %+v kept=%v", got, kept)
	}
}

func TestTheEmbeddingListingAppliesNoMarker(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-image-001", SupportedActions: []string{embedAction}}
	if _, kept := providerModel(m, embedAction); !kept {
		t.Fatal("an embedding model with a marker in its id is dropped")
	}
}

func TestAModelWithoutTheActionIsLeftOut(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-001", SupportedActions: []string{embedAction}}
	if _, kept := providerModel(m, chatAction); kept {
		t.Fatal("an embedding model is in the chat listing")
	}
}

func TestTheBackendDefaultsBecomeDefaults(t *testing.T) {
	m := chatModel("gemini-3.1-pro")
	m.Temperature, m.TopP, m.TopK = 1, 0.95, 64
	got, _ := providerModel(m, chatAction)
	want := model.ProfileConfig{
		Temperature: optional.Of(1.0),
		TopP:        optional.Of(0.95),
		TopK:        optional.Of(64),
	}
	if !reflect.DeepEqual(got.Defaults, want) {
		t.Fatalf("defaults %+v, want %+v", got.Defaults, want)
	}
	if got.SupportedParameters != nil {
		t.Fatalf("supported %v, want nil so that the provider list applies", got.SupportedParameters)
	}
}

func TestAModelWithNoTopKDropsTopK(t *testing.T) {
	m := chatModel("gemini-3.1-pro")
	m.TopK = 0
	got, _ := providerModel(m, chatAction)
	if slices.Contains(got.SupportedParameters, model.ParameterTopK) || len(got.SupportedParameters) != len(supportedParameters)-1 {
		t.Fatalf("supported %v, want the provider list less topK", got.SupportedParameters)
	}
	if got.Defaults.TopK.HasValue() {
		t.Fatal("a model with no topK has a topK default")
	}
}

func TestGemini35AndLaterListNoSamplingParametersOrThinkingBudget(t *testing.T) {
	m := chatModel("gemini-3.8-flash")
	m.Temperature, m.TopP, m.TopK = 1, 0.95, 64
	got, _ := providerModel(m, chatAction)
	want := []model.Parameter{model.ParameterMaxTokens, model.ParameterReasoningEffort, model.ParameterThinkingDisplay}
	if !slices.Equal(got.SupportedParameters, want) {
		t.Fatalf("supported %v, want %v", got.SupportedParameters, want)
	}
	if !reflect.DeepEqual(got.Defaults, model.ProfileConfig{}) {
		t.Fatalf("defaults %+v, want none", got.Defaults)
	}
}

func TestGeminiBefore3ListsNoReasoningEffort(t *testing.T) {
	got, _ := providerModel(chatModel("gemini-2.5-pro"), chatAction)
	if slices.Contains(got.SupportedParameters, model.ParameterReasoningEffort) || !slices.Contains(got.SupportedParameters, model.ParameterThinkingBudgetTokens) {
		t.Fatalf("supported %v, want thinkingBudgetTokens and no reasoningEffort", got.SupportedParameters)
	}
}

// Every listed parameter passes ValidateProfile, so the listing never offers
// what the profile check rejects.
func TestEveryListedParameterIsAccepted(t *testing.T) {
	for _, id := range []string{"gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3.1-pro", "gemini-3.8-flash"} {
		got, _ := providerModel(chatModel(id), chatAction)
		listed := got.SupportedParameters
		if listed == nil {
			listed = supportedParameters
		}
		for _, p := range listed {
			profile := &model.ProfileConfig{Model: id}
			switch p {
			case model.ParameterTemperature:
				profile.Temperature = optional.Of(0.5)
			case model.ParameterTopP:
				profile.TopP = optional.Of(0.9)
			case model.ParameterTopK:
				profile.TopK = optional.Of(40)
			case model.ParameterThinkingBudgetTokens:
				profile.ThinkingBudgetTokens = optional.Of(1024)
			case model.ParameterReasoningEffort:
				profile.ReasoningEffort = optional.Of(model.ReasoningEffort("low"))
			default:
				continue
			}
			if err := (googleProvider{}).ValidateProfile(profile); err != nil {
				t.Errorf("%s lists %s, but the profile check rejects it: %v", id, p, err)
			}
		}
	}
}

func TestOnlyAThinkingModelListsThinkingDisplays(t *testing.T) {
	thinking := chatModel("gemini-3.8-flash")
	thinking.Thinking = true
	got, _ := providerModel(thinking, chatAction)
	if !slices.Equal(got.ThinkingDisplays, acceptedThinkingDisplays) {
		t.Fatalf("thinking model displays %v, want %v", got.ThinkingDisplays, acceptedThinkingDisplays)
	}
	got, _ = providerModel(chatModel("gemini-2.0-flash"), chatAction)
	if got.ThinkingDisplays == nil || len(got.ThinkingDisplays) != 0 {
		t.Fatalf("model without thinking displays %#v, want an empty list", got.ThinkingDisplays)
	}
}

func TestMaxTemperatureBecomesTheTemperatureBound(t *testing.T) {
	m := chatModel("gemini-2.5-pro")
	m.MaxTemperature = 2
	got, _ := providerModel(m, chatAction)
	want := map[model.Parameter]catalog.Bounds{model.ParameterTemperature: {Min: 0, Max: 2, Step: 0.01}}
	if !reflect.DeepEqual(got.Bounds, want) {
		t.Fatalf("bounds %v, want %v", got.Bounds, want)
	}
}

func TestAnEmbeddingModelReturnsNoDefaultsAndNoBounds(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-001", SupportedActions: []string{embedAction},
		Temperature: 1, TopP: 0.95, MaxTemperature: 2}
	got, _ := providerModel(m, embedAction)
	if !reflect.DeepEqual(got.Defaults, model.ProfileConfig{}) || got.Bounds != nil || got.SupportedParameters != nil {
		t.Fatalf("got %+v, want only the id and name", got)
	}
}
