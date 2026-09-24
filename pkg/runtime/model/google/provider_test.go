package google

import (
	"context"
	"os"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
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
	if err := (&ModelProviderConfig{Vertex: &VertexConfig{ProjectID: "p", Location: "l", ServiceAccountKey: "s"}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestTheProviderDoesNotAcceptReasoningEffort(t *testing.T) {
	for _, parameter := range (googleProvider{}).SupportedParameters() {
		if parameter == model.ParameterReasoningEffort {
			t.Fatal("reasoningEffort listed")
		}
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
