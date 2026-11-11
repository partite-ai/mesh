package bedrock

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// pricingRecorder records the model ID that pricing gets.
type pricingRecorder struct {
	*modeltest.UsageRecorder
	pricedModel string
}

func (r *pricingRecorder) CalculateCost(ctx context.Context, input model.CostInput) (*model.CostBreakdown, error) {
	r.pricedModel = input.RequestedModel
	return r.UsageRecorder.CalculateCost(ctx, input)
}

// controlPlane starts a TLS server for the control plane and returns a
// provider that uses it. getProfile answers GetInferenceProfile; if it is nil,
// the server answers from applicationProfiles. runtime answers each request to
// /model/; if it is nil, such a request fails the test. The counter holds the
// number of control plane requests. The function empties the resolution cache.
func controlPlane(t *testing.T, getProfile, runtime http.HandlerFunc) (bedrockProvider, *atomic.Int32) {
	t.Helper()
	resolutions = newProfileCache(resolveCacheSize)
	if getProfile == nil {
		getProfile = serveProfiles(t)
	}
	calls := &atomic.Int32{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/inference-profiles" && r.URL.Query().Get("type") == "SYSTEM_DEFINED":
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(systemProfilesPage))
		case strings.HasPrefix(r.URL.Path, "/inference-profiles/"):
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			getProfile(w, r)
		case runtime != nil && strings.HasPrefix(r.URL.Path, "/model/"):
			runtime(w, r)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}, calls
}

// awsErrorServer starts a TLS server that answers every request with an AWS
// error of the given status and type. The answer tells the Anthropic SDK not
// to retry. The function empties the resolution cache.
func awsErrorServer(t *testing.T, status int, errorType string) bedrockProvider {
	t.Helper()
	resolutions = newProfileCache(resolveCacheSize)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Amzn-ErrorType", errorType)
		w.Header().Set("X-Should-Retry", "false")
		w.WriteHeader(status)
		w.Write([]byte(`{"message":"` + errorType + `"}`))
	}))
	t.Cleanup(srv.Close)
	return bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
}

func newTestModel(t *testing.T, p bedrockProvider, profile *model.ProfileConfig, options model.ModelOptions) model.Model {
	t.Helper()
	m, err := p.NewModel(context.Background(), apiKeyConfig(), apiKeySecrets, profile, options)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func rawConfig(c *ModelProviderConfig) json.RawMessage {
	raw, _ := json.Marshal(c)
	return raw
}

func userPart(text string) model.MessagePart {
	return model.NewUserMessagePart(serializable.VString(text))
}

func hello() model.MessagePart { return userPart("hello") }

type objectSchema map[string]any

func (s objectSchema) EncodeJSONSchema() map[string]any { return s }

var citySchema = objectSchema{
	"type":                 "object",
	"properties":           map[string]any{"city": map[string]any{"type": "string"}},
	"required":             []any{"city"},
	"additionalProperties": false,
}
