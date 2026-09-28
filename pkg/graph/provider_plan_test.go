package graph

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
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
		Name: name,
		Configuration: &model.ModelProfileConfigInput{
			Model: "claude", MaxTokens: graphql.OmittableOf(ptr(1024)),
		},
	}
}

// A plan lists what is removed, what is changed and what is written, for each
// kind of profile a provider holds.
func TestAPlanReadsWhatAnUpdateDoesToTheProfiles(t *testing.T) {
	models := []*configuration.ModelProfile{
		{ID: configuration.ModelProfileID(1), Name: "gone"},
		{ID: configuration.ModelProfileID(2), Name: "changed"},
	}
	embeddings := []*configuration.EmbeddingProfile{
		{ID: configuration.EmbeddingProfileID(7), Name: "small"},
	}

	plan, err := planModelProviderProfiles(context.Background(), openAIProvider(),
		optional.Uninitialized[json.RawMessage](), models, embeddings,
		model.UpdateModelProvider{
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(1),
			}),
			UpdateProfiles: graphql.OmittableOf([]*model.ModelProfileEdit{{
				ID:      configuration.ModelProfileID(2),
				Changes: &model.UpdateModelProfile{Name: omit("renamed")},
			}}),
			CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{{
				Name: "written",
				Configuration: &model.ModelProfileConfigInput{
					Model: "gpt",
				},
			}}),
			DeleteEmbeddingProfileIDs: graphql.OmittableOf([]configuration.EmbeddingProfileID{
				configuration.EmbeddingProfileID(7),
			}),
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Name: "large",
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
	models := []*configuration.ModelProfile{{ID: configuration.ModelProfileID(1), Name: "held"}}

	_, err := planModelProviderProfiles(context.Background(), anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(9),
			}),
		})
	if err == nil {
		t.Error("a plan took a model profile of another provider")
	}

	_, err = planModelProviderProfiles(context.Background(), anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), models, nil,
		model.UpdateModelProvider{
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

	_, err = planModelProviderProfiles(context.Background(), openAIProvider(),
		optional.Uninitialized[json.RawMessage](), nil,
		[]*configuration.EmbeddingProfile{{ID: configuration.EmbeddingProfileID(1)}},
		model.UpdateModelProvider{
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
	_, err := planModelProviderProfiles(context.Background(), anthropicProvider(),
		optional.Uninitialized[json.RawMessage](), nil, nil,
		model.UpdateModelProvider{
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Name: "embeds",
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
	params, err := modelProfileUpdateParams(configuration.ModelProviderTypeAnthropic,
		model.UpdateModelProfile{Name: omit("renamed")})
	if err != nil {
		t.Fatalf("modelProfileUpdateParams() = %v", err)
	}
	if params.ProfileConfig.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	params, err = modelProfileUpdateParams(configuration.ModelProviderTypeAnthropic,
		model.UpdateModelProfile{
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
	params, err := embeddingProfileUpdateParams(context.Background(), openAIProvider(),
		model.UpdateEmbeddingProfile{Name: omit("renamed")})
	if err != nil {
		t.Fatalf("embeddingProfileUpdateParams() = %v", err)
	}
	if params.ProfileConfig.IsSet() || params.Dimensions.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	params, err = embeddingProfileUpdateParams(context.Background(), openAIProvider(),
		model.UpdateEmbeddingProfile{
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
	_, err := modelProfileCreateParams(configuration.ModelProviderID(1), configuration.ModelProviderTypeOpenAI,
		&model.NewModelProfile{Name: "x", Configuration: &model.ModelProfileConfigInput{
			Model: "gpt-5", TopK: graphql.OmittableOf(ptr(3)),
		}})
	if err == nil || !strings.Contains(err.Error(), "topK") {
		t.Fatalf("got %v", err)
	}
}

// A provider that serves no embedding model refuses an embedding profile.
func TestAProviderThatDoesNotEmbedRefusesAnEmbeddingProfile(t *testing.T) {
	_, err := embeddingProfileCreateParams(context.Background(), anthropicProvider(),
		&model.NewEmbeddingProfile{Name: "x", Configuration: &model.EmbeddingProfileConfigInput{Model: "e", Dimensions: 3}})
	if err == nil || !strings.Contains(err.Error(), "no embedding model") {
		t.Fatalf("got %v; want a refusal that names no embedding model", err)
	}
}

// An update that replaces the provider config and edits an embedding profile
// in the same call checks the profile against the new config, not the stored
// one. The stored config here is not valid, so only the new one can pass.
func TestANestedEmbeddingEditIsCheckedAgainstTheNewProviderConfig(t *testing.T) {
	stale := openAIProvider()
	stale.ProviderConfig = json.RawMessage(`{"apiKey":""}`)
	in := model.UpdateModelProvider{
		CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
			Name:          "embeds",
			Configuration: &model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536},
		}}),
	}

	_, err := planModelProviderProfiles(context.Background(), stale, optional.Uninitialized[json.RawMessage](), nil, nil, in)
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("with the stored config only, got %v; want a refusal that names apiKey", err)
	}

	plan, err := planModelProviderProfiles(context.Background(), stale,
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
