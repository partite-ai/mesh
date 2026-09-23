package graph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
)

// anthropicProfileConfig reads a model's configuration profile of an
// Anthropic provider.
func anthropicProfileConfig(in *model.ModelProfileConfigInputAnthropic) any {
	return &anthropic.ModelProfileConfig{
		Model:                in.Model,
		MaxTokens:            in.MaxTokens,
		Temperature:          OptOfOmittable(in.Temperature),
		TopP:                 OptOfOmittable(in.TopP),
		TopK:                 OptOfOmittable(in.TopK),
		ThinkingBudgetTokens: OptOfOmittable(in.ThinkingBudgetTokens),
	}
}

// openAIProfileConfig reads a model's configuration profile of an OpenAI
// provider, or of one that answers like it.
func openAIProfileConfig(in *model.ModelProfileConfigInputOpenAi) (any, error) {
	var reasoningEffort optional.Optional[string]
	if in.ReasoningEffort.IsSet() && in.ReasoningEffort.Value() != nil {
		switch *in.ReasoningEffort.Value() {
		case model.OpenAIReasoningEffortLow:
			reasoningEffort = optional.Of("low")
		case model.OpenAIReasoningEffortMedium:
			reasoningEffort = optional.Of("medium")
		case model.OpenAIReasoningEffortHigh:
			reasoningEffort = optional.Of("high")
		default:
			return nil, fmt.Errorf("unknown reasoning effort: %s", in.ReasoningEffort.Value())
		}
	}
	return &openai.ModelProfileConfig{
		Model:           in.Model,
		Temperature:     OptOfOmittable(in.Temperature),
		MaxTokens:       OptOfOmittable(in.MaxTokens),
		TopP:            OptOfOmittable(in.TopP),
		ReasoningEffort: reasoningEffort,
	}, nil
}

// googleProfileConfig reads a model's configuration profile of a Google
// provider.
func googleProfileConfig(in *model.ModelProfileConfigInputGoogle) any {
	return &google.ModelProfileConfig{
		Model:                in.Model,
		Temperature:          OptOfOmittable(in.Temperature),
		MaxTokens:            OptOfOmittable(in.MaxTokens),
		TopP:                 OptOfOmittable(in.TopP),
		TopK:                 OptOfOmittable(in.TopK),
		ThinkingBudgetTokens: OptOfOmittable(in.ThinkingBudgetTokens),
	}
}

// newModelProfileConfig reads the configuration a new model profile needs for
// one provider type. Each type has its own shape, so the input must give the
// one its provider uses.
func newModelProfileConfig(providerType configuration.ModelProviderType,
	in *model.NewModelProfile,
) (json.RawMessage, error) {
	var conf any
	switch providerType {
	case configuration.ModelProviderTypeAnthropic:
		if !in.ConfigurationAnthropic.IsSet() || in.ConfigurationAnthropic.Value() == nil {
			return nil, fmt.Errorf("Anthropic profile configuration is required")
		}
		conf = anthropicProfileConfig(in.ConfigurationAnthropic.Value())
	case configuration.ModelProviderTypeOpenAI, configuration.ModelProviderTypeOpenAICompatible:
		if !in.ConfigurationOpenAi.IsSet() || in.ConfigurationOpenAi.Value() == nil {
			return nil, fmt.Errorf("OpenAI profile configuration is required")
		}
		held, err := openAIProfileConfig(in.ConfigurationOpenAi.Value())
		if err != nil {
			return nil, err
		}
		conf = held
	case configuration.ModelProviderTypeGoogleGenAI:
		if !in.ConfigurationGoogle.IsSet() || in.ConfigurationGoogle.Value() == nil {
			return nil, fmt.Errorf("Google profile configuration is required")
		}
		conf = googleProfileConfig(in.ConfigurationGoogle.Value())
	default:
		return nil, fmt.Errorf("a model profile of provider type %v", providerType)
	}
	return encodeProfileConfig(conf, "model profile")
}

// modelProfileConfigChange reads the configuration an update gives. It returns
// nothing when the update omits it, which leaves the stored one alone.
func modelProfileConfigChange(in model.UpdateModelProfile) (optional.Optional[json.RawMessage], error) {
	var conf any
	switch {
	case in.ConfigurationAnthropic.IsSet() && in.ConfigurationAnthropic.Value() != nil:
		conf = anthropicProfileConfig(in.ConfigurationAnthropic.Value())
	case in.ConfigurationOpenAi.IsSet() && in.ConfigurationOpenAi.Value() != nil:
		held, err := openAIProfileConfig(in.ConfigurationOpenAi.Value())
		if err != nil {
			return optional.Uninitialized[json.RawMessage](), err
		}
		conf = held
	case in.ConfigurationGoogle.IsSet() && in.ConfigurationGoogle.Value() != nil:
		conf = googleProfileConfig(in.ConfigurationGoogle.Value())
	default:
		return optional.Uninitialized[json.RawMessage](), nil
	}
	encoded, err := encodeProfileConfig(conf, "model profile")
	if err != nil {
		return optional.Uninitialized[json.RawMessage](), err
	}
	return optional.Of(encoded), nil
}

// encodeProfileConfig writes a configuration as the document that a profile
// holds.
func encodeProfileConfig(conf any, what string) (json.RawMessage, error) {
	encoded, err := json.Marshal(conf)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %s configuration: %w", what, err)
	}
	return json.RawMessage(encoded), nil
}

// tagsOfOmittable reads the tags an update gives, and nothing when it gives
// none.
func tagsOfOmittable[T any](in graphql.Omittable[[]T]) optional.Optional[[]T] {
	if !in.IsSet() {
		return optional.Uninitialized[[]T]()
	}
	return optional.Of(in.Value())
}

// modelProfileCreateParams turns what a caller gave into the model profile to
// write.
func modelProfileCreateParams(providerID configuration.ModelProviderID,
	providerType configuration.ModelProviderType, in *model.NewModelProfile,
) (*configuration.ModelProfileCreateParams, error) {
	if !providerType.SupportsModelProfiles() {
		return nil, fmt.Errorf("this model provider serves no model profile")
	}
	conf, err := newModelProfileConfig(providerType, in)
	if err != nil {
		return nil, err
	}
	return &configuration.ModelProfileCreateParams{
		Name:          in.Name,
		Description:   OptOfOmittable(in.Description),
		ProviderID:    providerID,
		ProfileConfig: conf,
		Tags:          in.Tags.Value(),
	}, nil
}

// modelProfileUpdateParams turns what a caller gave into the change to write.
func modelProfileUpdateParams(in model.UpdateModelProfile) (*configuration.ModelProfileUpdateParams, error) {
	conf, err := modelProfileConfigChange(in)
	if err != nil {
		return nil, err
	}
	return &configuration.ModelProfileUpdateParams{
		Name:          OptOfOmittable(in.Name),
		Description:   OptOfOmittable(in.Description),
		ProfileConfig: conf,
		Tags:          tagsOfOmittable(in.Tags),
	}, nil
}

// embeddingProfileCreateParams turns what a caller gave into the embedding
// profile to write.
func embeddingProfileCreateParams(providerID configuration.ModelProviderID,
	providerType configuration.ModelProviderType, in *model.NewEmbeddingProfile,
) (*configuration.EmbeddingProfileCreateParams, error) {
	if !providerType.SupportsEmbeddingProfiles() {
		return nil, fmt.Errorf("this model provider serves no embedding model")
	}
	conf, err := readEmbeddingProfileConfig(providerType, in.ConfigurationOpenAi, in.ConfigurationGoogle)
	if err != nil {
		return nil, err
	}
	return &configuration.EmbeddingProfileCreateParams{
		Name:          in.Name,
		Description:   OptOfOmittable(in.Description),
		ProviderID:    providerID,
		ProfileConfig: conf.config,
		Dimensions:    conf.dimensions,
	}, nil
}

// embeddingProfileUpdateParams turns what a caller gave into the change to
// write. The width of the vectors comes with the configuration, so a change of
// one is a change of both.
func embeddingProfileUpdateParams(providerType configuration.ModelProviderType,
	in model.UpdateEmbeddingProfile,
) (*configuration.EmbeddingProfileUpdateParams, error) {
	params := &configuration.EmbeddingProfileUpdateParams{
		Name:        OptOfOmittable(in.Name),
		Description: OptOfOmittable(in.Description),
	}
	if in.ConfigurationOpenAi.IsSet() || in.ConfigurationGoogle.IsSet() {
		conf, err := readEmbeddingProfileConfig(providerType, in.ConfigurationOpenAi, in.ConfigurationGoogle)
		if err != nil {
			return nil, err
		}
		params.ProfileConfig = optional.Of(conf.config)
		params.Dimensions = optional.Of(conf.dimensions)
	}
	return params, nil
}

// A modelProfileChange is one model profile to change, with the change to
// write. An embeddingProfileChange is the same for an embedding profile.
type modelProfileChange struct {
	id     configuration.ModelProfileID
	params *configuration.ModelProfileUpdateParams
}

type embeddingProfileChange struct {
	id     configuration.EmbeddingProfileID
	params *configuration.EmbeddingProfileUpdateParams
}

// A modelProviderPlan is what one update does to the profiles of a provider,
// worked out against the profiles it already has.
//
// It is built before anything is written, so a plan naming a profile of another
// provider, or the same profile twice, is rejected with nothing changed.
type modelProviderPlan struct {
	// Within each kind, remove, change and add run in that order, so one call
	// can delete a profile and create another with the same name.
	removeModels []configuration.ModelProfileID
	changeModels []modelProfileChange
	addModels    []*configuration.ModelProfileCreateParams

	removeEmbeddings []configuration.EmbeddingProfileID
	changeEmbeddings []embeddingProfileChange
	addEmbeddings    []*configuration.EmbeddingProfileCreateParams
}

// planModelProviderProfiles reads what an update of a provider does to its
// profiles.
//
// models and embeddings are the provider's current profiles. Every ID in the
// input must be one of them, and may appear only once.
func planModelProviderProfiles(provider *configuration.ModelProvider,
	models []*configuration.ModelProfile, embeddings []*configuration.EmbeddingProfile,
	in model.UpdateModelProvider,
) (*modelProviderPlan, error) {
	out := &modelProviderPlan{}

	standingModels := make(map[configuration.ModelProfileID]bool, len(models))
	for _, held := range models {
		standingModels[held.ID] = true
	}
	namedModels := make(map[configuration.ModelProfileID]bool)
	claimModel := func(id configuration.ModelProfileID) error {
		if !standingModels[id] {
			return fmt.Errorf("model profile %s is not a profile of this provider",
				id.ExternalRepresentation())
		}
		if namedModels[id] {
			return fmt.Errorf("model profile %s is named more than one time by this update",
				id.ExternalRepresentation())
		}
		namedModels[id] = true
		return nil
	}

	for _, id := range in.DeleteProfileIDs.Value() {
		if err := claimModel(id); err != nil {
			return nil, err
		}
		out.removeModels = append(out.removeModels, id)
	}
	for _, edit := range in.UpdateProfiles.Value() {
		if edit == nil || edit.Changes == nil {
			return nil, fmt.Errorf("a model profile to change with no changes")
		}
		if err := claimModel(edit.ID); err != nil {
			return nil, err
		}
		params, err := modelProfileUpdateParams(*edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeModels = append(out.changeModels, modelProfileChange{id: edit.ID, params: params})
	}
	for _, held := range in.CreateProfiles.Value() {
		if held == nil {
			return nil, fmt.Errorf("a model profile to write with no fields")
		}
		params, err := modelProfileCreateParams(provider.ID, provider.ProviderType, held)
		if err != nil {
			return nil, err
		}
		out.addModels = append(out.addModels, params)
	}

	standingEmbeddings := make(map[configuration.EmbeddingProfileID]bool, len(embeddings))
	for _, held := range embeddings {
		standingEmbeddings[held.ID] = true
	}
	namedEmbeddings := make(map[configuration.EmbeddingProfileID]bool)
	claimEmbedding := func(id configuration.EmbeddingProfileID) error {
		if !standingEmbeddings[id] {
			return fmt.Errorf("embedding profile %s is not a profile of this provider",
				id.ExternalRepresentation())
		}
		if namedEmbeddings[id] {
			return fmt.Errorf("embedding profile %s is named more than one time by this update",
				id.ExternalRepresentation())
		}
		namedEmbeddings[id] = true
		return nil
	}

	for _, id := range in.DeleteEmbeddingProfileIDs.Value() {
		if err := claimEmbedding(id); err != nil {
			return nil, err
		}
		out.removeEmbeddings = append(out.removeEmbeddings, id)
	}
	for _, edit := range in.UpdateEmbeddingProfiles.Value() {
		if edit == nil || edit.Changes == nil {
			return nil, fmt.Errorf("an embedding profile to change with no changes")
		}
		if err := claimEmbedding(edit.ID); err != nil {
			return nil, err
		}
		params, err := embeddingProfileUpdateParams(provider.ProviderType, *edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeEmbeddings = append(out.changeEmbeddings,
			embeddingProfileChange{id: edit.ID, params: params})
	}
	for _, held := range in.CreateEmbeddingProfiles.Value() {
		if held == nil {
			return nil, fmt.Errorf("an embedding profile to write with no fields")
		}
		params, err := embeddingProfileCreateParams(provider.ID, provider.ProviderType, held)
		if err != nil {
			return nil, err
		}
		out.addEmbeddings = append(out.addEmbeddings, params)
	}
	return out, nil
}

// runModelProviderPlan writes the plan, in the order it holds. It runs in the
// transaction of the update that built it, so the provider and its profiles
// commit together.
func (r *Resolver) runModelProviderPlan(ctx context.Context, plan *modelProviderPlan) error {
	for _, id := range plan.removeModels {
		if err := r.modelProfileQueries.DeleteModelProfile(ctx, id); err != nil {
			log.Error(ctx, "failed to delete model profile", "modelProfileID", id, "error", err)
			return err
		}
	}
	for _, change := range plan.changeModels {
		if _, err := r.modelProfileQueries.UpdateModelProfile(ctx, change.id, change.params); err != nil {
			log.Error(ctx, "failed to update model profile", "modelProfileID", change.id, "error", err)
			return err
		}
	}
	for _, params := range plan.addModels {
		if _, err := r.modelProfileQueries.CreateModelProfile(ctx, params); err != nil {
			log.Error(ctx, "failed to create model profile", "name", params.Name, "error", err)
			return err
		}
	}

	for _, id := range plan.removeEmbeddings {
		if err := r.embeddingProfileQueries.DeleteEmbeddingProfile(ctx, id); err != nil {
			log.Error(ctx, "failed to delete embedding profile", "embeddingProfileID", id, "error", err)
			return err
		}
	}
	for _, change := range plan.changeEmbeddings {
		if _, err := r.embeddingProfileQueries.UpdateEmbeddingProfile(ctx, change.id, change.params); err != nil {
			log.Error(ctx, "failed to update embedding profile",
				"embeddingProfileID", change.id, "error", err)
			return err
		}
	}
	for _, params := range plan.addEmbeddings {
		if _, err := r.embeddingProfileQueries.CreateEmbeddingProfile(ctx, params); err != nil {
			log.Error(ctx, "failed to create embedding profile", "name", params.Name, "error", err)
			return err
		}
	}
	return nil
}
