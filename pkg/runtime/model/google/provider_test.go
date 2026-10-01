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
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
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
	for _, m := range models {
		if len(m.ID) > 7 && m.ID[:7] == "models/" {
			t.Fatalf("id keeps the models/ prefix: %s", m.ID)
		}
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

// Google answers an invalid key with a 400, not a 401. isRejection reads a
// 400 as a rejection too.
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
	t.Logf("bad key (expect a 400): %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}
	if err := provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw,
		&model.ProfileConfig{Model: "gemini-2.5-flash", MaxTokens: optional.Of(16)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeGoogleGenAI, raw, &model.ProfileConfig{Model: "no-such-model"})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("unknown model: %v", err)
	}
}
