package google

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestExactlyOneBackendMustBeSet(t *testing.T) {
	cases := map[string]*ModelProviderConfig{
		"neither":        {},
		"both":           {Gemini: &GeminiApiConfig{ApiKey: "k"}, Vertex: &VertexConfig{ProjectID: "p", Location: "l", ServiceAccountKey: "s"}},
		"gemini no key":  {Gemini: &GeminiApiConfig{}},
		"vertex no proj": {Vertex: &VertexConfig{Location: "l", ServiceAccountKey: "s"}},
		"vertex no loc":  {Vertex: &VertexConfig{ProjectID: "p", ServiceAccountKey: "s"}},
		"vertex no key":  {Vertex: &VertexConfig{ProjectID: "p", Location: "l"}},
	}
	for name, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("%s should not validate", name)
		}
	}
	if err := (&ModelProviderConfig{Gemini: &GeminiApiConfig{ApiKey: "k"}}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (&ModelProviderConfig{Vertex: &VertexConfig{ProjectID: "p", Location: "l", ServiceAccountKey: serviceAccountKey(t)}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestListingAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Skip("GEMINI_API_KEY not set")
	}
	c := &ModelProviderConfig{Gemini: &GeminiApiConfig{ApiKey: key}}
	models, err := googleProvider{}.ListModels(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	embeds, err := googleProvider{}.ListEmbeddingModels(context.Background(), c)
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

// serviceAccountKey is a well-formed service account document with a key
// made for the test. DetectDefault parses the private key when it builds
// the token source, so the key must be a real RSA key.
func serviceAccountKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	doc, err := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     "p",
		"private_key_id": "k1",
		"private_key":    string(pemKey),
		"client_email":   "sa@p.iam.gserviceaccount.com",
		"client_id":      "1",
		"token_uri":      "https://oauth2.googleapis.com/token",
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(doc)
}

func TestAServiceAccountKeyMustParse(t *testing.T) {
	vertex := func(key string) *ModelProviderConfig {
		return &ModelProviderConfig{Vertex: &VertexConfig{ProjectID: "p", Location: "l", ServiceAccountKey: key}}
	}
	if err := vertex("not json").Validate(); err == nil {
		t.Fatal("a key that is not JSON validated")
	} else if !strings.Contains(err.Error(), "vertex.serviceAccountKey") {
		t.Fatalf("the error does not name the field: %v", err)
	}
	if err := vertex(`{"project_id":"p"}`).Validate(); err == nil {
		t.Fatal("a key with no credential type validated")
	}
	if err := vertex(serviceAccountKey(t)).Validate(); err != nil {
		t.Fatalf("a well-formed key did not validate: %v", err)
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
	raw, _ := json.Marshal(&ModelProviderConfig{Gemini: &GeminiApiConfig{ApiKey: key}})
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeGoogleGenAI, raw); err != nil {
		t.Fatalf("good key: %v", err)
	}
	badRaw, _ := json.Marshal(&ModelProviderConfig{Gemini: &GeminiApiConfig{ApiKey: key[:len(key)-1] + "0"}})
	err := provider.ProbeCredentials(ctx, model.ProviderTypeGoogleGenAI, badRaw)
	t.Logf("bad key (expect a 400 or 401): %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}
	if err := provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw,
		// Low effort keeps the thinking short, so the answer fits in maxTokens
		// and comes back inside the probe's timeout.
		&model.ProfileConfig{Model: "gemini-3.8-flash", MaxTokens: optional.Of(1024),
			ReasoningEffort: optional.Of(model.ReasoningEffortLow)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw, &model.ProfileConfig{Model: "no-such-model"})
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
		if _, kept := providerModel(chatModel(id), chatAction, false); kept {
			t.Errorf("%s is kept", id)
		}
	}
}

func TestTheChatListingKeepsAChatModel(t *testing.T) {
	got, kept := providerModel(chatModel("gemini-2.5-pro"), chatAction, false)
	if !kept || got.ID != "gemini-2.5-pro" || got.DisplayName != "gemini-2.5-pro" {
		t.Fatalf("got %+v kept=%v", got, kept)
	}
}

func TestTheEmbeddingListingAppliesNoMarker(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-image-001", SupportedActions: []string{embedAction}}
	if _, kept := providerModel(m, embedAction, false); !kept {
		t.Fatal("an embedding model with a marker in its id is dropped")
	}
}

func TestAModelWithoutTheActionIsLeftOut(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-001", SupportedActions: []string{embedAction}}
	if _, kept := providerModel(m, chatAction, false); kept {
		t.Fatal("an embedding model is in the chat listing")
	}
}

func TestTheBackendDefaultsBecomeDefaults(t *testing.T) {
	m := chatModel("gemini-3.1-pro")
	m.Temperature, m.TopP, m.TopK = 1, 0.95, 64
	got, _ := providerModel(m, chatAction, false)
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
	got, _ := providerModel(m, chatAction, false)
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
	got, _ := providerModel(m, chatAction, false)
	want := []model.Parameter{model.ParameterMaxTokens, model.ParameterReasoningEffort, model.ParameterThinkingDisplay}
	if !slices.Equal(got.SupportedParameters, want) {
		t.Fatalf("supported %v, want %v", got.SupportedParameters, want)
	}
	if !reflect.DeepEqual(got.Defaults, model.ProfileConfig{}) {
		t.Fatalf("defaults %+v, want none", got.Defaults)
	}
}

func TestGeminiBefore3ListsNoReasoningEffort(t *testing.T) {
	got, _ := providerModel(chatModel("gemini-2.5-pro"), chatAction, false)
	if slices.Contains(got.SupportedParameters, model.ParameterReasoningEffort) || !slices.Contains(got.SupportedParameters, model.ParameterThinkingBudgetTokens) {
		t.Fatalf("supported %v, want thinkingBudgetTokens and no reasoningEffort", got.SupportedParameters)
	}
}

// Every listed parameter passes ValidateProfile, so the listing never offers
// what the profile check rejects.
func TestEveryListedParameterIsAccepted(t *testing.T) {
	for _, id := range []string{"gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3.1-pro", "gemini-3.8-flash"} {
		got, _ := providerModel(chatModel(id), chatAction, false)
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
	got, _ := providerModel(thinking, chatAction, false)
	if !slices.Equal(got.ThinkingDisplays, acceptedThinkingDisplays) {
		t.Fatalf("thinking model displays %v, want %v", got.ThinkingDisplays, acceptedThinkingDisplays)
	}
	got, _ = providerModel(chatModel("gemini-2.0-flash"), chatAction, false)
	if got.ThinkingDisplays == nil || len(got.ThinkingDisplays) != 0 {
		t.Fatalf("model without thinking displays %#v, want an empty list", got.ThinkingDisplays)
	}
}

func TestAVertexModelLeavesTheThinkingDisplaysToTheCatalog(t *testing.T) {
	got, ok := providerModel(vertexModel("gemini-3.8-flash"), chatAction, true)
	if !ok || got.ThinkingDisplays != nil {
		t.Fatalf("ok %v, displays %#v; want nil", ok, got.ThinkingDisplays)
	}
}

func TestMaxTemperatureBecomesTheTemperatureBound(t *testing.T) {
	m := chatModel("gemini-2.5-pro")
	m.MaxTemperature = 2
	got, _ := providerModel(m, chatAction, false)
	want := map[model.Parameter]catalog.Bounds{model.ParameterTemperature: {Min: 0, Max: 2, Step: 0.01}}
	if !reflect.DeepEqual(got.Bounds, want) {
		t.Fatalf("bounds %v, want %v", got.Bounds, want)
	}
}

func TestAnEmbeddingModelReturnsNoDefaultsAndNoBounds(t *testing.T) {
	m := &genai.Model{Name: "models/gemini-embedding-001", SupportedActions: []string{embedAction},
		Temperature: 1, TopP: 0.95, MaxTemperature: 2}
	got, _ := providerModel(m, embedAction, false)
	if !reflect.DeepEqual(got.Defaults, model.ProfileConfig{}) || got.Bounds != nil || got.SupportedParameters != nil {
		t.Fatalf("got %+v, want only the id and name", got)
	}
}

func vertexModel(id string) *genai.Model {
	return &genai.Model{Name: "publishers/google/models/" + id, DisplayName: id}
}

func TestTheVertexListingStripsThePublisherPath(t *testing.T) {
	got, kept := providerModel(vertexModel("gemini-2.5-pro"), chatAction, true)
	if !kept || got.ID != "gemini-2.5-pro" {
		t.Fatalf("got %+v kept=%v", got, kept)
	}
}

func TestTheVertexListingClassifiesByID(t *testing.T) {
	for _, tc := range []struct {
		id     string
		action string
		kept   bool
	}{
		{"gemini-2.5-pro", chatAction, true},
		{"gemini-2.5-pro", embedAction, false},
		{"gemini-embedding-001", chatAction, false},
		{"gemini-embedding-001", embedAction, true},
		{"text-embedding-005", chatAction, false},
		{"text-embedding-005", embedAction, true},
		{"imagen-4.0-generate-001", chatAction, false},
		{"imagen-4.0-generate-001", embedAction, false},
		{"gemini-2.5-flash-image", chatAction, false},
	} {
		if _, kept := providerModel(vertexModel(tc.id), tc.action, true); kept != tc.kept {
			t.Errorf("%s in the %s listing: kept=%v, want %v", tc.id, tc.action, kept, tc.kept)
		}
	}
}

func TestAVertexChatModelKeepsTheProviderRules(t *testing.T) {
	got, _ := providerModel(vertexModel("gemini-3.1-pro"), chatAction, true)
	if got.SupportedParameters != nil || got.Bounds != nil || !reflect.DeepEqual(got.Defaults, model.ProfileConfig{}) {
		t.Fatalf("got %+v, want only the id and name", got)
	}
}

func TestAVertexChatModelListsNoParameterItsVersionRejects(t *testing.T) {
	got, _ := providerModel(vertexModel("gemini-3.8-flash"), chatAction, true)
	want := []model.Parameter{model.ParameterMaxTokens, model.ParameterReasoningEffort, model.ParameterThinkingDisplay}
	if !slices.Equal(got.SupportedParameters, want) {
		t.Fatalf("supported %v, want %v", got.SupportedParameters, want)
	}
}
