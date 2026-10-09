package graph

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// anthropicProvider is a provider that serves model profiles and no embedding
// model, which is what most of the tests below read.
func anthropicProvider() *configuration.ModelProvider {
	return &configuration.ModelProvider{
		ID:             configuration.ModelProviderID(1),
		Name:           "anthropic",
		ProviderType:   configuration.ModelProviderTypeAnthropic,
		ProviderConfig: json.RawMessage(`{"apiKey":"k"}`),
	}
}

// openAIProvider serves both kinds of profile.
func openAIProvider() *configuration.ModelProvider {
	return &configuration.ModelProvider{
		ID:             configuration.ModelProviderID(1),
		Name:           "openai",
		ProviderType:   configuration.ModelProviderTypeOpenAI,
		ProviderConfig: json.RawMessage(`{"apiKey":"k"}`),
	}
}

func anthropicProfileInput(name string) *model.NewModelProfile {
	return &model.NewModelProfile{
		Probe: true,
		Name:  name,
		Configuration: &model.ModelProfileConfigInput{
			Model: "claude", MaxTokens: graphql.OmittableOf(ptr(1024)),
		},
	}
}

// A plan lists what is removed, what is changed and what is written, for each
// kind of profile a provider holds.
func TestAPlanReadsWhatAnUpdateDoesToTheProfiles(t *testing.T) {
	f := newFakeProbes()
	models := []*configuration.ModelProfile{
		{ID: configuration.ModelProfileID(1), Name: "gone"},
		{ID: configuration.ModelProfileID(2), Name: "changed"},
	}
	embeddings := []*configuration.EmbeddingProfile{
		{ID: configuration.EmbeddingProfileID(7), Name: "small"},
	}

	plan, err := planModelProviderProfiles(context.Background(), f.registry, openAIProvider(),
		optional.Uninitialized[json.RawMessage](), models, embeddings,
		model.UpdateModelProvider{
			Probe: true,
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(1),
			}),
			UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
				ID:      configuration.ModelProfileID(2),
				Changes: &model.UpdateModelProfile{Probe: true, Name: omit("renamed")},
			}}),
			CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{{
				Probe: true,
				Name:  "written",
				Configuration: &model.ModelProfileConfigInput{
					Model: "gpt",
				},
			}}),
			DeleteEmbeddingProfileIDs: graphql.OmittableOf([]configuration.EmbeddingProfileID{
				configuration.EmbeddingProfileID(7),
			}),
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Probe: true,
				Name:  "large",
				Configuration: &model.EmbeddingProfileConfigInput{
					Model: "text-embedding-3-large", Dimensions: 3072,
				},
			}}),
		})
	if err != nil {
		t.Fatalf("planModelProviderProfiles() = %v", err)
	}
	if len(plan.removeModels) != 1 || len(plan.changeModels) != 1 || len(plan.addModels) != 1 {
		t.Errorf("the plan removes %d, changes %d and writes %d model profiles, want one of each",
			len(plan.removeModels), len(plan.changeModels), len(plan.addModels))
	}
	if len(plan.removeEmbeddings) != 1 || len(plan.addEmbeddings) != 1 {
		t.Errorf("the plan removes %d and writes %d embedding profiles, want one of each",
			len(plan.removeEmbeddings), len(plan.addEmbeddings))
	}
	if plan.addModels[0].Name != "written" || plan.addModels[0].ProviderID != configuration.ModelProviderID(1) {
		t.Errorf("the profile to write is %+v, want one of this provider", plan.addModels[0])
	}
	if plan.addEmbeddings[0].Dimensions != 3072 {
		t.Errorf("the embedding profile to write holds %d dimensions, want the 3072 it was given",
			plan.addEmbeddings[0].Dimensions)
	}
}

// A plan is refused where it names a profile of another provider, or one
// profile more than one time.
func TestAPlanRefusesAProfileItCannotChange(t *testing.T) {
	f := newFakeProbes()
	models := []*configuration.ModelProfile{{ID: configuration.ModelProfileID(1), Name: "held"}}

	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{
			Probe: true,
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(9),
			}),
		})
	if err == nil {
		t.Error("a plan took a model profile of another provider")
	}

	_, err = planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{
			Probe: true,
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(1),
			}),
			UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
				ID:      configuration.ModelProfileID(1),
				Changes: &model.UpdateModelProfile{},
			}}),
		})
	if err == nil {
		t.Error("a plan removed and changed one model profile together")
	}

	_, err = planModelProviderProfiles(context.Background(), f.registry, openAIProvider(),
		optional.Uninitialized[json.RawMessage](), nil,
		[]*configuration.EmbeddingProfile{{ID: configuration.EmbeddingProfileID(1)}},
		model.UpdateModelProvider{
			Probe: true,
			DeleteEmbeddingProfileIDs: graphql.OmittableOf([]configuration.EmbeddingProfileID{
				configuration.EmbeddingProfileID(2),
			}),
		})
	if err == nil {
		t.Error("a plan took an embedding profile of another provider")
	}
}

// A plan is refused where it writes an embedding profile under a provider
// that serves no embedding model.
func TestAPlanRefusesAnEmbeddingProfileWhereTheProviderServesNone(t *testing.T) {
	f := newFakeProbes()
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{
			Probe: true,
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Probe: true,
				Name:  "embeds",
				Configuration: &model.EmbeddingProfileConfigInput{
					Model: "text-embedding-3-small", Dimensions: 1536,
				},
			}}),
		})
	if err == nil {
		t.Fatal("a plan wrote an embedding profile under a provider that serves no embedding model")
	}
	if !strings.Contains(err.Error(), "no embedding model") {
		t.Errorf("the refusal reads %q, want it to state that the provider serves none", err)
	}
}

// An update that omits the configuration leaves the stored one, and one that
// gives a configuration writes it.
func TestWhatAnUpdateDoesToTheConfigurationOfAProfile(t *testing.T) {
	f := newFakeProbes()
	params, err := modelProfileUpdateParams(f.registry, configuration.ModelProviderTypeAnthropic,
		model.UpdateModelProfile{Probe: true, Name: omit("renamed")})
	if err != nil {
		t.Fatalf("modelProfileUpdateParams() = %v", err)
	}
	if params.ProfileConfig.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	params, err = modelProfileUpdateParams(f.registry, configuration.ModelProviderTypeAnthropic,
		model.UpdateModelProfile{
			Probe: true,
			Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{
				Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048)),
			}),
		})
	if err != nil {
		t.Fatalf("modelProfileUpdateParams() = %v", err)
	}
	if !params.ProfileConfig.IsSet() {
		t.Fatal("an update that states a configuration wrote none")
	}
	if !strings.Contains(string(params.ProfileConfig.Value()), "claude") {
		t.Errorf("the configuration reads %s, want the model it was given", params.ProfileConfig.Value())
	}
}

// The width of the vectors comes with the configuration of an embedding
// profile, so an update that gives one gives both.
func TestAnEmbeddingProfileUpdateCarriesTheWidthWithTheConfiguration(t *testing.T) {
	f := newFakeProbes()
	params, err := embeddingProfileUpdateParams(context.Background(), f.registry, openAIProvider(),
		model.UpdateEmbeddingProfile{Probe: true, Name: omit("renamed")})
	if err != nil {
		t.Fatalf("embeddingProfileUpdateParams() = %v", err)
	}
	if params.ProfileConfig.IsSet() || params.Dimensions.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	params, err = embeddingProfileUpdateParams(context.Background(), f.registry, openAIProvider(),
		model.UpdateEmbeddingProfile{
			Probe: true,
			Configuration: graphql.OmittableOf(&model.EmbeddingProfileConfigInput{
				Model: "text-embedding-3-small", Dimensions: 1536,
			}),
		})
	if err != nil {
		t.Fatalf("embeddingProfileUpdateParams() = %v", err)
	}
	if !params.Dimensions.IsSet() || params.Dimensions.Value() != 1536 {
		t.Errorf("the update wrote %v dimensions, want the 1536 it was given", params.Dimensions)
	}
}

// A profile that sets a parameter its provider does not accept is refused
// before anything is written.
func TestAProfileWithAnUnsupportedParameterIsRefused(t *testing.T) {
	f := newFakeProbes()
	_, err := modelProfileCreateParams(f.registry, configuration.ModelProviderID(1), configuration.ModelProviderTypeOpenAI,
		&model.NewModelProfile{Probe: true, Name: "x", Configuration: &model.ModelProfileConfigInput{
			Model: "gpt-5", TopK: graphql.OmittableOf(ptr(3)),
		}})
	if err == nil || !strings.Contains(err.Error(), "topK") {
		t.Fatalf("got %v", err)
	}
}

// A provider that serves no embedding model refuses an embedding profile.
func TestAProviderThatDoesNotEmbedRefusesAnEmbeddingProfile(t *testing.T) {
	f := newFakeProbes()
	_, err := embeddingProfileCreateParams(context.Background(), f.registry, anthropicProvider(),
		&model.NewEmbeddingProfile{Probe: true, Name: "x", Configuration: &model.EmbeddingProfileConfigInput{Model: "e", Dimensions: 3}})
	if err == nil || !strings.Contains(err.Error(), "no embedding model") {
		t.Fatalf("got %v; want a refusal that names no embedding model", err)
	}
}

// An update that replaces the provider config and edits an embedding profile
// in the same call checks the profile against the new config, not the stored
// one. The stored config here is not valid, so only the new one can pass.
func TestANestedEmbeddingEditIsCheckedAgainstTheNewProviderConfig(t *testing.T) {
	f := newFakeProbes()
	stale := openAIProvider()
	stale.ProviderConfig = json.RawMessage(`{"apiKey":""}`)
	in := model.UpdateModelProvider{
		Probe: true,
		CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
			Probe:         true,
			Name:          "embeds",
			Configuration: &model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536},
		}}),
	}

	_, err := planModelProviderProfiles(context.Background(), f.registry, stale, optional.Uninitialized[json.RawMessage](), nil, nil, in)
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("with the stored config only, got %v; want a refusal that names apiKey", err)
	}

	plan, err := planModelProviderProfiles(context.Background(), f.registry, stale,
		optional.Of(json.RawMessage(`{"apiKey":"k"}`)), nil, nil, in)
	if err != nil {
		t.Fatalf("with the new config, got %v", err)
	}
	if len(plan.addEmbeddings) != 1 {
		t.Fatalf("got %d embedding profiles to add, want 1", len(plan.addEmbeddings))
	}
	if string(stale.ProviderConfig) != `{"apiKey":""}` {
		t.Errorf("the planner changed the caller's row to %s", stale.ProviderConfig)
	}
}

func TestACredentialsOnlyUpdateProbesTheCredentialsAndNoProfile(t *testing.T) {
	f := newFakeProbes()
	models := []*configuration.ModelProfile{{ID: configuration.ModelProfileID(1), Name: "held", ProfileConfig: json.RawMessage(`{"model":"claude","maxTokens":1024}`)}}
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"rotated"}`)), models, nil, model.UpdateModelProvider{Probe: true})
	if err != nil {
		t.Fatal(err)
	}
	profiles, credentials, _ := f.count()
	if credentials != 1 || profiles != 0 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
}

func TestACredentialsUpdateWithProbeFalseSkipsTheCredentialProbe(t *testing.T) {
	f := newFakeProbes()
	f.listErr = statusError(401)
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"unchecked"}`)), nil, nil, model.UpdateModelProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if _, credentials, _ := f.count(); credentials != 0 {
		t.Fatalf("%d credential probes ran", credentials)
	}
}

func TestRefusedCredentialsFailThePlanBeforeAnyProfileProbe(t *testing.T) {
	f := newFakeProbes()
	f.listErr = statusError(401)
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"bad"}`)), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a"), anthropicProfileInput("b")})})
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the provider refused the credentials: ") {
		t.Fatalf("got %q", err.Error())
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

func TestUnverifiedCredentialsLetTheProfileProbesRun(t *testing.T) {
	f := newFakeProbes()
	f.listErr = statusError(503)
	plan, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"k"}`)), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a")})})
	if err != nil || len(plan.addModels) != 1 {
		t.Fatalf("got %v", err)
	}
	if profiles, _, _ := f.count(); profiles != 1 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

func TestANewProfileIsProbed(t *testing.T) {
	f := newFakeProbes()
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a")})})
	if err != nil {
		t.Fatal(err)
	}
	if profiles, credentials, _ := f.count(); profiles != 1 || credentials != 0 {
		t.Fatalf("profile probes %d, credential probes %d", profiles, credentials)
	}
}

func TestAChangedConfigurationIsProbedAndARenameIsNot(t *testing.T) {
	f := newFakeProbes()
	stored := json.RawMessage(`{"model":"claude","maxTokens":1024}`)
	models := []*configuration.ModelProfile{{ID: configuration.ModelProfileID(2), Name: "held", ProfileConfig: stored}}

	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{Probe: true, UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
			ID:      configuration.ModelProfileID(2),
			Changes: &model.UpdateModelProfile{Probe: true, Name: omit("renamed"), Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(1024))})},
		}})})
	if err != nil {
		t.Fatal(err)
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("a rename with the same configuration ran %d probes", profiles)
	}

	_, err = planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{Probe: true, UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
			ID:      configuration.ModelProfileID(2),
			Changes: &model.UpdateModelProfile{Probe: true, Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))})},
		}})})
	if err != nil {
		t.Fatal(err)
	}
	if profiles, _, _ := f.count(); profiles != 1 {
		t.Fatalf("a changed configuration ran %d probes", profiles)
	}
}

func TestARejectedNestedProfileFailsThePlan(t *testing.T) {
	f := newFakeProbes()
	f.modelErr = statusError(404)
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a")})})
	if !errors.Is(err, provider.ErrProbeFailed) || !strings.Contains(err.Error(), "model claude with maxTokens") {
		t.Fatalf("got %v", err)
	}
}

func TestAnUnverifiedNestedProfileIsWritten(t *testing.T) {
	f := newFakeProbes()
	f.modelErr = statusError(429)
	plan, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a")})})
	if err != nil || len(plan.addModels) != 1 {
		t.Fatalf("got %v", err)
	}
}

func TestAWrongDimensionsEmbeddingProfileFailsThePlan(t *testing.T) {
	f := newFakeProbes()
	f.vector = []float32{1, 2}
	_, err := planModelProviderProfiles(context.Background(), f.registry, openAIProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
			Probe:         true,
			Name:          "embeds",
			Configuration: &model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536},
		}})})
	if !errors.Is(err, provider.ErrProbeFailed) || !errors.Is(err, rtmodel.ErrDimensionMismatch) {
		t.Fatalf("got %v", err)
	}
}

func TestAPlanNamingAnotherProvidersProfileFailsBeforeAnyProbe(t *testing.T) {
	f := newFakeProbes()
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"k"}`)), nil, nil,
		model.UpdateModelProvider{
			Probe:            true,
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{configuration.ModelProfileID(9)}),
			CreateProfiles:   graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("a")}),
		})
	if err == nil {
		t.Fatal("the plan took another provider's profile")
	}
	if profiles, credentials, _ := f.count(); profiles != 0 || credentials != 0 {
		t.Fatalf("profile probes %d, credential probes %d", profiles, credentials)
	}
}

// A client sets probe false to save a profile for a model the provider does
// not serve yet. The plan writes it and sends nothing to the provider.
func TestAProfileWithProbeFalseIsWrittenAndNotProbed(t *testing.T) {
	f := newFakeProbes()
	f.modelErr = statusError(404)
	unprobed := anthropicProfileInput("a")
	unprobed.Probe = false
	plan, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{unprobed})})
	if err != nil || len(plan.addModels) != 1 {
		t.Fatalf("got %v", err)
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

func TestAChangedConfigurationWithProbeFalseIsNotProbed(t *testing.T) {
	f := newFakeProbes()
	f.modelErr = statusError(404)
	models := []*configuration.ModelProfile{{ID: configuration.ModelProfileID(2), Name: "held", ProfileConfig: json.RawMessage(`{"model":"claude","maxTokens":1024}`)}}
	plan, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{Probe: true, UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
			ID:      configuration.ModelProfileID(2),
			Changes: &model.UpdateModelProfile{Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))})},
		}})})
	if err != nil || len(plan.changeModels) != 1 {
		t.Fatalf("got %v", err)
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

// Each profile is probed or not by its own field. A rejected sibling still
// fails the whole plan.
func TestARejectedSiblingFailsAPlanThatHoldsAProbeFalseProfile(t *testing.T) {
	f := newFakeProbes()
	f.modelErr = statusError(404)
	unprobed := anthropicProfileInput("a")
	unprobed.Probe = false
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{unprobed, anthropicProfileInput("b")})})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
	if profiles, _, _ := f.count(); profiles != 1 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

func TestProbeFalseDoesNotSkipTheCredentialProbe(t *testing.T) {
	f := newFakeProbes()
	f.listErr = statusError(401)
	unprobed := anthropicProfileInput("a")
	unprobed.Probe = false
	_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
		optional.Of(json.RawMessage(`{"apiKey":"bad"}`)), nil, nil,
		model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{unprobed})})
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("got %v", err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 0 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
}

func profilesNamed(names ...string) []*model.NewModelProfile {
	out := make([]*model.NewModelProfile, 0, len(names))
	for _, name := range names {
		in := anthropicProfileInput(name)
		in.Configuration.Model = name
		out = append(out, in)
	}
	return out
}

func waitFor(t *testing.T, what string, want func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !want() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAtMostFourProbesAreInFlight(t *testing.T) {
	f := newFakeProbes()
	f.block = make(chan struct{})
	var wg sync.WaitGroup
	var planErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, planErr = planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
			optional.Uninitialized[json.RawMessage](), nil, nil,
			model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf(profilesNamed("a", "b", "c", "d", "e", "f", "g", "h", "i"))})
	}()
	waitFor(t, "four probes to start", func() bool { p, _, _ := f.count(); return p == 4 })
	time.Sleep(50 * time.Millisecond)
	if started, _, _ := f.count(); started != 4 {
		t.Fatalf("%d probes started while four were blocked", started)
	}
	close(f.block)
	wg.Wait()
	if planErr != nil {
		t.Fatal(planErr)
	}
	if started, _, maxInFlight := f.count(); started != 9 || maxInFlight != 4 {
		t.Fatalf("started %d, max in flight %d", started, maxInFlight)
	}
}

// "bad" answers 404 at once. "slow" never answers and ends only when the
// errgroup cancels it after the rejection. The plan's error must be the
// rejection of "bad", not the cancellation of "slow".
func TestTheFirstRejectionIsThePlansErrorNotASiblingsCancellation(t *testing.T) {
	f := newFakeProbes()
	f.block = make(chan struct{})
	f.answers = map[string]error{"bad": statusError(404)}
	f.hold = map[string]bool{"slow": true}
	done := make(chan error, 1)
	go func() {
		_, err := planModelProviderProfiles(context.Background(), f.registry, anthropicProvider(),
			optional.Uninitialized[json.RawMessage](), nil, nil,
			model.UpdateModelProvider{Probe: true, CreateProfiles: graphql.OmittableOf(profilesNamed("bad", "slow"))})
		done <- err
	}()
	waitFor(t, "two probes to start", func() bool { p, _, _ := f.count(); return p == 2 })
	close(f.block)
	err := <-done
	if !errors.Is(err, provider.ErrProbeFailed) || errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), "the provider rejected the profile: model bad with ") {
		t.Fatalf("got %q", err.Error())
	}
	if f.cancelled() != 1 {
		t.Fatalf("the slow probe was cancelled %d times, want 1", f.cancelled())
	}
}
