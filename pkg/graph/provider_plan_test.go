package graph

import (
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// anthropicProvider is a provider that serves model profiles and no embedding
// model, which is what most of the tests below read.
func anthropicProvider() *configuration.ModelProvider {
	return &configuration.ModelProvider{
		ID:           configuration.ModelProviderID(1),
		Name:         "anthropic",
		ProviderType: configuration.ModelProviderTypeAnthropic,
	}
}

// openAIProvider serves both kinds of profile.
func openAIProvider() *configuration.ModelProvider {
	return &configuration.ModelProvider{
		ID:           configuration.ModelProviderID(1),
		Name:         "openai",
		ProviderType: configuration.ModelProviderTypeOpenAI,
	}
}

func anthropicProfileInput(name string) *model.NewModelProfile {
	return &model.NewModelProfile{
		Name: name,
		ConfigurationAnthropic: graphql.OmittableOf(&model.ModelProfileConfigInputAnthropic{
			Model: "claude", MaxTokens: 1024,
		}),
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

	plan, err := planModelProviderProfiles(openAIProvider(), models, embeddings,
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
				ConfigurationOpenAi: graphql.OmittableOf(&model.ModelProfileConfigInputOpenAi{
					Model: "gpt",
				}),
			}}),
			DeleteEmbeddingProfileIDs: graphql.OmittableOf([]configuration.EmbeddingProfileID{
				configuration.EmbeddingProfileID(7),
			}),
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Name: "large",
				ConfigurationOpenAi: graphql.OmittableOf(&model.EmbeddingProfileConfigInputOpenAi{
					Model: "text-embedding-3-large", Dimensions: 3072,
				}),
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

	_, err := planModelProviderProfiles(anthropicProvider(), models, nil,
		model.UpdateModelProvider{
			DeleteProfileIDs: graphql.OmittableOf([]configuration.ModelProfileID{
				configuration.ModelProfileID(9),
			}),
		})
	if err == nil {
		t.Error("a plan took a model profile of another provider")
	}

	_, err = planModelProviderProfiles(anthropicProvider(), models, nil,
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

	_, err = planModelProviderProfiles(openAIProvider(), nil,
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

// A profile written under a provider must give the configuration that provider
// uses, and a provider that serves no embedding model cannot take one.
func TestAPlanAppliesTheRulesOfEachProfile(t *testing.T) {
	_, err := planModelProviderProfiles(anthropicProvider(), nil, nil,
		model.UpdateModelProvider{
			CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{{
				Name: "wrong shape",
				ConfigurationOpenAi: graphql.OmittableOf(&model.ModelProfileConfigInputOpenAi{
					Model: "gpt",
				}),
			}}),
		})
	if err == nil {
		t.Error("a plan wrote an OpenAI profile under an Anthropic provider")
	}

	_, err = planModelProviderProfiles(anthropicProvider(), nil, nil,
		model.UpdateModelProvider{
			CreateEmbeddingProfiles: graphql.OmittableOf([]*model.NewEmbeddingProfile{{
				Name: "embeds",
				ConfigurationOpenAi: graphql.OmittableOf(&model.EmbeddingProfileConfigInputOpenAi{
					Model: "text-embedding-3-small", Dimensions: 1536,
				}),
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
	held, err := modelProfileUpdateParams(model.UpdateModelProfile{Name: omit("renamed")})
	if err != nil {
		t.Fatalf("modelProfileUpdateParams() = %v", err)
	}
	if held.ProfileConfig.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	held, err = modelProfileUpdateParams(model.UpdateModelProfile{
		ConfigurationAnthropic: graphql.OmittableOf(&model.ModelProfileConfigInputAnthropic{
			Model: "claude", MaxTokens: 2048,
		}),
	})
	if err != nil {
		t.Fatalf("modelProfileUpdateParams() = %v", err)
	}
	if !held.ProfileConfig.IsSet() {
		t.Fatal("an update that states a configuration wrote none")
	}
	if !strings.Contains(string(held.ProfileConfig.Value()), "claude") {
		t.Errorf("the configuration reads %s, want the model it was given", held.ProfileConfig.Value())
	}
}

// The width of the vectors comes with the configuration of an embedding
// profile, so an update that gives one gives both.
func TestAnEmbeddingProfileUpdateCarriesTheWidthWithTheConfiguration(t *testing.T) {
	held, err := embeddingProfileUpdateParams(configuration.ModelProviderTypeOpenAI,
		model.UpdateEmbeddingProfile{Name: omit("renamed")})
	if err != nil {
		t.Fatalf("embeddingProfileUpdateParams() = %v", err)
	}
	if held.ProfileConfig.IsSet() || held.Dimensions.IsSet() {
		t.Error("an update that states no configuration wrote one")
	}

	held, err = embeddingProfileUpdateParams(configuration.ModelProviderTypeOpenAI,
		model.UpdateEmbeddingProfile{
			ConfigurationOpenAi: graphql.OmittableOf(&model.EmbeddingProfileConfigInputOpenAi{
				Model: "text-embedding-3-small", Dimensions: 1536,
			}),
		})
	if err != nil {
		t.Fatalf("embeddingProfileUpdateParams() = %v", err)
	}
	if !held.Dimensions.IsSet() || held.Dimensions.Value() != 1536 {
		t.Errorf("the update wrote %v dimensions, want the 1536 it was given", held.Dimensions)
	}
}
