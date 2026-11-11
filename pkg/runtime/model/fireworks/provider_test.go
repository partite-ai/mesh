package fireworks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func accountsServer(t *testing.T, fail bool) (*httptest.Server, *[]string) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case fail && strings.HasPrefix(r.URL.Path, "/v1/accounts/"):
			http.Error(w, "boom", http.StatusInternalServerError)
		case r.URL.Path == "/v1/accounts/fireworks/models":
			if r.URL.Query().Get("pageToken") == "" {
				json.NewEncoder(w).Encode(map[string]any{
					"models": []map[string]any{
						{"name": "accounts/fireworks/models/llama-v3p1-8b-instruct", "displayName": "Llama 3.1 8B", "kind": "HF_BASE_MODEL", "state": "READY", "supportsServerless": true},
						{"name": "accounts/fireworks/models/uploading", "displayName": "Uploading", "kind": "HF_BASE_MODEL", "state": "UPLOADING", "supportsServerless": true},
						{"name": "accounts/fireworks/models/dedicated-only", "displayName": "Dedicated", "kind": "HF_BASE_MODEL", "state": "READY", "supportsServerless": false,
							"deployedModelRefs": []map[string]any{{"name": "accounts/fireworks/deployedModels/x", "state": "DEPLOYED"}}},
					},
					"nextPageToken": "p2",
				})
			} else {
				json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{
					{"name": "accounts/fireworks/models/embed", "displayName": "Embed", "kind": "EMBEDDING_MODEL", "state": "READY", "supportsServerless": true},
				}})
			}
		case r.URL.Path == "/v1/accounts/acme/models":
			json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{
				{"name": "accounts/acme/models/tuned", "displayName": "Tuned", "kind": "HF_PEFT_ADDON", "state": "READY",
					"deployedModelRefs": []map[string]any{{"name": "accounts/acme/deployedModels/t", "state": "DEPLOYED", "default": true}}},
				{"name": "accounts/acme/models/lora", "displayName": "LoRA", "kind": "HF_PEFT_ADDON", "state": "READY", "supportsServerless": true},
				{"name": "accounts/acme/models/parked", "displayName": "Parked", "kind": "HF_BASE_MODEL", "state": "READY",
					"deployedModelRefs": []map[string]any{{"name": "accounts/acme/deployedModels/p", "state": "DEPLOYING"}}},
			}})
		case r.URL.Path == "/inference/v1/models":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{{"id": "accounts/fireworks/models/fallback", "object": "model"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	return srv, &paths
}

// The public catalog keeps only what Fireworks serves serverlessly. Another
// account's deployment is not reachable with this key, whatever its state.
func TestListingReadsThePublicCatalogAndFilters(t *testing.T) {
	srv, _ := accountsServer(t, false)
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "accounts/fireworks/models/llama-v3p1-8b-instruct" || got[0].DisplayName != "Llama 3.1 8B" {
		t.Fatalf("got %+v", got)
	}
}

// The user's account keeps a model that is serverless or has a deployment
// that is up. A deployment still coming up does not count.
func TestListingMergesTheUserAccount(t *testing.T) {
	srv, paths := accountsServer(t, false)
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{AccountID: "acme"}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].ID != "accounts/acme/models/tuned" || got[2].ID != "accounts/acme/models/lora" {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(strings.Join(*paths, " "), "/v1/accounts/acme/models") {
		t.Fatalf("user account not read: %v", *paths)
	}
}

func TestTheTwoInclusionRules(t *testing.T) {
	ready := func(kind string, serverless bool, refs ...string) accountModel {
		m := accountModel{Name: "n", Kind: kind, State: "READY", SupportsServerless: serverless}
		for _, state := range refs {
			m.DeployedModelRefs = append(m.DeployedModelRefs, deployedModelRef{State: state})
		}
		return m
	}
	cases := []struct {
		name            string
		m               accountModel
		public, account bool
	}{
		{"serverless base model", ready("HF_BASE_MODEL", true), true, true},
		{"serverless addon", ready("HF_PEFT_ADDON", true), true, true},
		{"deployed only", ready("HF_BASE_MODEL", false, "DEPLOYED"), false, true},
		{"deploying only", ready("HF_BASE_MODEL", false, "DEPLOYING"), false, false},
		{"one of two deployments up", ready("HF_BASE_MODEL", false, "UNDEPLOYING", "DEPLOYED"), false, true},
		{"nothing serving it", ready("HF_BASE_MODEL", false), false, false},
		{"serverless embedding model", ready("EMBEDDING_MODEL", true), false, false},
		{"serverless draft addon", ready("DRAFT_ADDON", true), false, false},
		{"not ready", accountModel{Kind: "HF_BASE_MODEL", State: "UPLOADING", SupportsServerless: true}, false, false},
	}
	for _, c := range cases {
		if got := servedPublicly(c.m); got != c.public {
			t.Errorf("%s: servedPublicly = %v, want %v", c.name, got, c.public)
		}
		if got := servedForAccount(c.m); got != c.account {
			t.Errorf("%s: servedForAccount = %v, want %v", c.name, got, c.account)
		}
	}
}

func TestListingFallsBackToTheInferenceRoute(t *testing.T) {
	srv, _ := accountsServer(t, true)
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "accounts/fireworks/models/fallback" {
		t.Fatalf("got %+v", got)
	}
}

// A server that echoes back the same page token forever must not hang the
// listing. The second request, for the repeated token, ends the loop.
func TestListingStopsWhenThePageTokenDoesNotAdvance(t *testing.T) {
	const stuckToken = "stuck"
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{"name": "accounts/fireworks/models/llama-v3p1-8b-instruct", "displayName": "Llama 3.1 8B", "kind": "HF_BASE_MODEL", "state": "READY", "supportsServerless": true},
				},
				"nextPageToken": stuckToken,
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{}, "nextPageToken": stuckToken})
	}))
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "accounts/fireworks/models/llama-v3p1-8b-instruct" {
		t.Fatalf("got %+v", got)
	}
	if len(paths) != 2 {
		t.Fatalf("got %d requests, want 2: %v", len(paths), paths)
	}
}

func TestReasoningEffortAcceptsThreeValues(t *testing.T) {
	p := fireworksProvider{}
	for _, ok := range []string{"low", "medium", "high"} {
		if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort(ok))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", ReasoningEffort: optional.Of(model.ReasoningEffort("none"))}); err == nil {
		t.Fatal("none should be rejected")
	}
}

func TestTheProviderReportsTheChatParameters(t *testing.T) {
	if got := (fireworksProvider{}).SupportedParameters(); len(got) != 5 {
		t.Fatalf("got %v", got)
	}
}

// listAccount uses net/http and not an SDK, so it returns the status in a
// HTTPStatusError. Without it, isRejection cannot read a 403.
func TestARefusedAccountRouteCarriesItsStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not your account", http.StatusForbidden)
	}))
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	_, err := p.listAccount(context.Background(), "k", "acme", servedForAccount)
	var statusErr *provider.HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusForbidden {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), "acme") || !strings.Contains(err.Error(), "not your account") {
		t.Fatalf("the message lost the account or the body: %q", err.Error())
	}
}

// If both routes fail, ListModels joins both errors in one error, the
// documented route's first. The registry reads the first status in the
// error, so the 401 from the documented route counts as a refusal next to
// the 404 from the inference route. Both errors must stay in the chain.
func TestAJoinedListingErrorCarriesBothRoutesAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/accounts/") {
			http.Error(w, "bad key", http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	p := fireworksProvider{apiBase: srv.URL, inferenceBase: srv.URL + "/inference/v1"}
	_, err := p.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	var statusErr *provider.HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the documented route's answer is lost: %v", err)
	}
	if !errors.Is(err, provider.ErrNoModelListing) {
		t.Fatalf("the inference route's answer is lost: %v", err)
	}
}

// Fireworks answers an unknown account id with a 404 on the documented
// route. isRejection reads the 404 as a rejection.
func TestProbesAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("FIREWORKS_API_KEY")
	if key == "" {
		t.Skip("FIREWORKS_API_KEY not set")
	}
	ctx := context.Background()
	secrets := provider.GivenSecrets{APIKeySecret: []byte(key)}
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeFireworks, json.RawMessage(`{}`), secrets); err != nil {
		t.Fatalf("good key: %v", err)
	}
	badRaw, _ := json.Marshal(&ModelProviderConfig{AccountID: "no-such-account-partite-probe"})
	err := provider.ProbeCredentials(ctx, model.ProviderTypeFireworks, badRaw, secrets)
	t.Logf("unknown account: %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("unknown account: %v", err)
	}
}
