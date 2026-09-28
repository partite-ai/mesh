package fireworks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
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
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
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
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k", AccountID: "acme"})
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
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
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
	got, err := p.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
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
	if err := (&ModelProviderConfig{}).Validate(); err == nil {
		t.Fatal("empty key should fail")
	}
}
