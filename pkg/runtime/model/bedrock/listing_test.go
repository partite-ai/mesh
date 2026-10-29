package bedrock

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// listingServer serves the recorded API responses of the three listings. If
// application is not empty, it replaces the recorded application profiles.
func listingServer(t *testing.T, application string) bedrockProvider {
	t.Helper()
	serve := func(w http.ResponseWriter, name string) {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Error(err)
		}
		w.Write(raw)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		kind := r.URL.Query().Get("type")
		switch {
		case r.URL.Path == "/foundation-models":
			serve(w, "foundation_models.json")
		case r.URL.Path == "/inference-profiles" && kind == "SYSTEM_DEFINED":
			serve(w, "system_profiles.json")
		case r.URL.Path == "/inference-profiles" && kind == "APPLICATION" && application != "":
			w.Write([]byte(application))
		case r.URL.Path == "/inference-profiles" && kind == "APPLICATION":
			serve(w, "application_profiles.json")
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
}

func fixtureListing(t *testing.T, embeddings bool) []provider.ProviderModel {
	t.Helper()
	got, err := listingServer(t, "").list(context.Background(), apiKeyConfig(), embeddings)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func idsOf(models []provider.ProviderModel) []string {
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids
}

func find(t *testing.T, models []provider.ProviderModel, id string) provider.ProviderModel {
	t.Helper()
	for _, m := range models {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("%q is not in the listing %v", id, idsOf(models))
	return provider.ProviderModel{}
}

func TestChatListing(t *testing.T) {
	listed := []string{
		"us.anthropic.claude-sonnet-4-6",  // a profile-only model, listed through its profile
		"amazon.nova-lite-v1:0",           // an on-demand foundation model
		"meta.llama3-3-70b-instruct-v1:0", // an on-demand foundation model
	}
	notListed := []string{
		"anthropic.claude-sonnet-4-6",                  // no on-demand type
		"meta.llama3-1-8b-instruct-v1:0:128k",          // no inference type
		"anthropic.claude-sonnet-4-5-20250929-v1:0",    // legacy
		"us.anthropic.claude-sonnet-4-5-20250929-v1:0", // profile of a legacy model
		"global.anthropic.claude-sonnet-4-5-20250929-v1:0",
		"stability.stable-fast-upscale-v1:0", // image model
		"us.stability.stable-fast-upscale-v1:0",
		"amazon.titan-embed-text-v2:0", // embedding model
		"cohere.embed-v4:0",
		"us.cohere.embed-v4:0",
		"global.cohere.embed-v4:0",
	}
	ids := idsOf(fixtureListing(t, false))
	for _, id := range listed {
		if !slices.Contains(ids, id) {
			t.Errorf("%s is not listed: %v", id, ids)
		}
	}
	for _, id := range notListed {
		if slices.Contains(ids, id) {
			t.Errorf("%s is listed", id)
		}
	}
}

func TestClaudeEntriesCarryTheAnthropicParametersAndThinkingValues(t *testing.T) {
	got := find(t, fixtureListing(t, false), "us.anthropic.claude-sonnet-4-6")
	if !slices.Equal(got.SupportedParameters, anthropic.SupportedParameters()) {
		t.Errorf("SupportedParameters = %v", got.SupportedParameters)
	}
	if want := anthropic.RulesFor("claude-sonnet-4-6").ThinkingTypes(); !slices.Equal(got.ThinkingTypes, want) {
		t.Errorf("ThinkingTypes = %v, want %v", got.ThinkingTypes, want)
	}
	if want := anthropic.RulesFor("claude-sonnet-4-6").ThinkingDisplays(); !slices.Equal(got.ThinkingDisplays, want) {
		t.Errorf("ThinkingDisplays = %v, want %v", got.ThinkingDisplays, want)
	}
}

func TestConverseEntriesCarryTheConverseParametersAndNoThinking(t *testing.T) {
	got := find(t, fixtureListing(t, false), "amazon.nova-lite-v1:0")
	if !slices.Equal(got.SupportedParameters, converseParameters) {
		t.Errorf("SupportedParameters = %v", got.SupportedParameters)
	}
	if got.ThinkingTypes == nil || len(got.ThinkingTypes) != 0 {
		t.Errorf("ThinkingTypes = %#v, want empty and non-nil", got.ThinkingTypes)
	}
	if got.ThinkingDisplays == nil || len(got.ThinkingDisplays) != 0 {
		t.Errorf("ThinkingDisplays = %#v, want empty and non-nil", got.ThinkingDisplays)
	}
}

func TestAnApplicationProfileIsListedByItsARNWithItsCatalogID(t *testing.T) {
	const arn = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/flgurbu9ex2c"
	got := find(t, fixtureListing(t, false), arn)
	if got.CatalogID != "us.amazon.nova-2-lite-v1:0" {
		t.Errorf("CatalogID = %q", got.CatalogID)
	}
	if got.DisplayName != "Nova 2 Lite (mesh-bedrock-design-test)" {
		t.Errorf("DisplayName = %q", got.DisplayName)
	}
}

func TestAnApplicationProfileWithNoModelsIsSkipped(t *testing.T) {
	const arn = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/none"
	p := listingServer(t, `{"inferenceProfileSummaries":[{"inferenceProfileArn":"`+arn+`"}]}`)
	got, err := p.ListModels(context.Background(), apiKeyConfig())
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(idsOf(got), arn) {
		t.Error("a profile with no models is listed")
	}
}

func TestListModelsReadsTheThreeListings(t *testing.T) {
	const applicationARN = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/flgurbu9ex2c"
	ids := idsOf(fixtureListing(t, false))
	for _, want := range []string{"amazon.nova-lite-v1:0", "us.anthropic.claude-sonnet-4-6", applicationARN} {
		if !slices.Contains(ids, want) {
			t.Errorf("%s is not listed: %v", want, ids)
		}
	}
}

func TestListModelsRejectsAConfigWithoutCredentials(t *testing.T) {
	_, err := bedrockProvider{}.ListModels(context.Background(), &ModelProviderConfig{Region: "us-east-2"})
	if err == nil || !strings.Contains(err.Error(), "set apiKey or staticKeys") {
		t.Fatalf("got %v, want the validation error", err)
	}
}

func TestAFailedListingDecidesTheCredentialsProbe(t *testing.T) {
	cases := []struct {
		status    int
		errorType string
		want      error
	}{
		{http.StatusForbidden, "AccessDeniedException", provider.ErrCredentialsRejected},
		{http.StatusTooManyRequests, "ThrottlingException", provider.ErrProbeUnverified},
		{http.StatusServiceUnavailable, "ServiceUnavailableException", provider.ErrProbeUnverified},
	}
	for _, tc := range cases {
		t.Run(tc.errorType, func(t *testing.T) {
			p := awsErrorServer(t, tc.status, tc.errorType)
			err := probeRegistry(p).ProbeCredentials(context.Background(), model.ProviderTypeBedrock, rawConfig(apiKeyConfig()))
			if !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestEmbeddingListingHasTheThreeFamiliesOnly(t *testing.T) {
	ids := idsOf(fixtureListing(t, true))
	for _, want := range []string{"amazon.titan-embed-text-v2:0", "us.cohere.embed-v4:0"} {
		if !slices.Contains(ids, want) {
			t.Errorf("%s is not listed: %v", want, ids)
		}
	}
	for _, id := range ids {
		if !familyOf(id).embeds() {
			t.Errorf("%s is listed, but it is not an embedding model", id)
		}
	}
}

func TestTheListingReadsEveryPageOfProfiles(t *testing.T) {
	var calls int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/inference-profiles":
			calls++
			if r.URL.Query().Get("nextToken") == "" {
				w.Write([]byte(`{"inferenceProfileSummaries":[{"inferenceProfileId":"us.one","models":[]}],"nextToken":"page2"}`))
				return
			}
			w.Write([]byte(`{"inferenceProfileSummaries":[{"inferenceProfileId":"us.two","models":[]}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
	system, err := listProfiles(context.Background(), p.controlClient(&ModelProviderConfig{Region: "us-east-2", APIKey: "key"}), types.InferenceProfileTypeSystemDefined)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, profile := range system {
		ids = append(ids, *profile.InferenceProfileId)
	}
	if !slices.Equal(ids, []string{"us.one", "us.two"}) || calls != 2 {
		t.Errorf("profiles = %v after %d calls, want both pages", ids, calls)
	}
}
