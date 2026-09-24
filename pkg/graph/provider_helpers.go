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
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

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

// validatedProfileConfig reads a profile input and applies the provider's
// rules to it.
func validatedProfileConfig(providerType configuration.ModelProviderType,
	in *model.ModelProfileConfigInput,
) (json.RawMessage, error) {
	if in == nil {
		return nil, fmt.Errorf("a model profile needs a configuration")
	}
	conf := profileConfigFromInput(in)
	if err := provider.ValidateProfileConfig(providerType, conf); err != nil {
		return nil, err
	}
	return encodeProfileConfig(conf, "model profile")
}

// modelProfileCreateParams turns what a caller gave into the model profile to
// write.
func modelProfileCreateParams(providerID configuration.ModelProviderID,
	providerType configuration.ModelProviderType, in *model.NewModelProfile,
) (*configuration.ModelProfileCreateParams, error) {
	conf, err := validatedProfileConfig(providerType, in.Configuration)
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
// An update that omits the configuration leaves the stored one.
func modelProfileUpdateParams(providerType configuration.ModelProviderType,
	in model.UpdateModelProfile,
) (*configuration.ModelProfileUpdateParams, error) {
	params := &configuration.ModelProfileUpdateParams{
		Name:        OptOfOmittable(in.Name),
		Description: OptOfOmittable(in.Description),
		Tags:        tagsOfOmittable(in.Tags),
	}
	if in.Configuration.IsSet() && in.Configuration.Value() != nil {
		conf, err := validatedProfileConfig(providerType, in.Configuration.Value())
		if err != nil {
			return nil, err
		}
		params.ProfileConfig = optional.Of(conf)
	}
	return params, nil
}

// validatedEmbeddingConfig reads an embedding profile input and asks the
// provider to build an embedder over it, which applies the vendor's rules.
// The embedder is discarded.
func validatedEmbeddingConfig(ctx context.Context, modelProvider *configuration.ModelProvider,
	in *model.EmbeddingProfileConfigInput,
) (json.RawMessage, int, error) {
	if in == nil {
		return nil, 0, fmt.Errorf("an embedding profile needs a configuration")
	}
	if !provider.SupportsEmbeddings(modelProvider.ProviderType) {
		return nil, 0, fmt.Errorf("model provider type %s serves no embedding model", modelProvider.ProviderType)
	}
	conf := embeddingConfigFromInput(in)
	if _, err := provider.NewEmbedder(ctx, modelProvider.ProviderType, modelProvider.ProviderConfig, conf); err != nil {
		return nil, 0, err
	}
	encoded, err := encodeProfileConfig(conf, "embedding profile")
	if err != nil {
		return nil, 0, err
	}
	return encoded, conf.Dimensions, nil
}

// embeddingProfileCreateParams turns what a caller gave into the embedding
// profile to write.
func embeddingProfileCreateParams(ctx context.Context, modelProvider *configuration.ModelProvider,
	in *model.NewEmbeddingProfile,
) (*configuration.EmbeddingProfileCreateParams, error) {
	conf, dimensions, err := validatedEmbeddingConfig(ctx, modelProvider, in.Configuration)
	if err != nil {
		return nil, err
	}
	return &configuration.EmbeddingProfileCreateParams{
		Name:          in.Name,
		Description:   OptOfOmittable(in.Description),
		ProviderID:    modelProvider.ID,
		ProfileConfig: conf,
		Dimensions:    dimensions,
	}, nil
}

// embeddingProfileUpdateParams turns what a caller gave into the change to
// write. The width of the vectors comes with the configuration, so a change of
// one is a change of both.
func embeddingProfileUpdateParams(ctx context.Context, modelProvider *configuration.ModelProvider,
	in model.UpdateEmbeddingProfile,
) (*configuration.EmbeddingProfileUpdateParams, error) {
	params := &configuration.EmbeddingProfileUpdateParams{
		Name:        OptOfOmittable(in.Name),
		Description: OptOfOmittable(in.Description),
	}
	if in.Configuration.IsSet() && in.Configuration.Value() != nil {
		conf, dimensions, err := validatedEmbeddingConfig(ctx, modelProvider, in.Configuration.Value())
		if err != nil {
			return nil, err
		}
		params.ProfileConfig = optional.Of(conf)
		params.Dimensions = optional.Of(dimensions)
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
//
// updatedConfig is the provider config the same update writes, if it writes
// one. The nested profiles are checked against it, because that is the
// config they will run under.
func planModelProviderProfiles(ctx context.Context, modelProvider *configuration.ModelProvider,
	updatedConfig optional.Optional[json.RawMessage],
	models []*configuration.ModelProfile, embeddings []*configuration.EmbeddingProfile,
	in model.UpdateModelProvider,
) (*modelProviderPlan, error) {
	if updatedConfig.HasValue() {
		effective := *modelProvider
		effective.ProviderConfig = updatedConfig.Value()
		modelProvider = &effective
	}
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
		params, err := modelProfileUpdateParams(modelProvider.ProviderType, *edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeModels = append(out.changeModels, modelProfileChange{id: edit.ID, params: params})
	}
	for _, profileIn := range in.CreateProfiles.Value() {
		if profileIn == nil {
			return nil, fmt.Errorf("a model profile to write with no fields")
		}
		params, err := modelProfileCreateParams(modelProvider.ID, modelProvider.ProviderType, profileIn)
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
		params, err := embeddingProfileUpdateParams(ctx, modelProvider, *edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeEmbeddings = append(out.changeEmbeddings,
			embeddingProfileChange{id: edit.ID, params: params})
	}
	for _, profileIn := range in.CreateEmbeddingProfiles.Value() {
		if profileIn == nil {
			return nil, fmt.Errorf("an embedding profile to write with no fields")
		}
		params, err := embeddingProfileCreateParams(ctx, modelProvider, profileIn)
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
