package cerebras

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestTheProviderOmitsTopK(t *testing.T) {
	for _, parameter := range (cerebrasProvider{}).SupportedParameters() {
		if parameter == model.ParameterTopK {
			t.Fatal("topK listed")
		}
	}
}

func TestReasoningEffortAcceptsNoneAndThreeLevels(t *testing.T) {
	p := cerebrasProvider{}
	for _, ok := range []string{"none", "low", "medium", "high"} {
		if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort(ok))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort("xhigh"))}); err == nil {
		t.Fatal("xhigh should be rejected")
	}
}

func TestListingReadsTheModelsRoute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{{"id": "llama3.1-8b", "object": "model"}}})
	}))
	defer srv.Close()
	got, err := (cerebrasProvider{base: srv.URL + "/v1"}).ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "llama3.1-8b" {
		t.Fatalf("got %+v", got)
	}
}
