package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"
	"golang.org/x/sync/errgroup"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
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

// resolveCredentials returns the provider type and the stored configuration
// that a ModelProviderCredentials input names. It reads a stored provider in a
// transaction of its own, so its caller can then call the provider with none
// open.
func (r *Resolver) resolveCredentials(ctx context.Context, in model.ModelProviderCredentials) (rtmodel.ProviderType, json.RawMessage, error) {
	hasID := in.ProviderID.IsSet() && in.ProviderID.Value() != nil
	hasUnsaved := in.Unsaved.IsSet() && in.Unsaved.Value() != nil
	if hasID == hasUnsaved {
		return 0, nil, errors.New("credentials must set exactly one of providerID and unsaved")
	}
	if hasID {
		stored, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.ModelProvider, error) {
			return r.modelProviderQueries.GetModelProvider(ctx, *in.ProviderID.Value())
		})
		if err != nil {
			return 0, nil, fmt.Errorf("failed to get model provider: %w", err)
		}
		modelProvider, err := r.modelProviderWithSecrets(ctx, stored)
		if err != nil {
			return 0, nil, err
		}
		return modelProvider.ProviderType, modelProvider.ProviderConfig, nil
	}
	unsaved := in.Unsaved.Value()
	adapter, err := adapterForGraphQL(unsaved.ProviderType)
	if err != nil {
		return 0, nil, err
	}
	if n := setProviderConfigMembers(unsaved.ProviderConfig); n != 1 {
		return 0, nil, fmt.Errorf("providerConfig must set exactly one member, got %d", n)
	}
	conf, err := adapter.providerConfigFromInput(unsaved.ProviderConfig)
	if err != nil {
		return 0, nil, err
	}
	if err := r.providers.ValidateProviderConfig(adapter.providerType(), conf); err != nil {
		return 0, nil, err
	}
	return adapter.providerType(), conf, nil
}

// modelProviderWithSecrets returns a stored provider with its secrets put back
// in its config, for calling the provider.
func (r *Resolver) modelProviderWithSecrets(ctx context.Context, stored *configuration.ModelProvider) (*configuration.ModelProvider, error) {
	config, err := provider.ConfigWithSecrets(ctx, r.credentials, stored.ID.ExternalRepresentation(), stored.ProviderConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to read the model provider's secrets: %w", err)
	}
	withSecrets := *stored
	withSecrets.ProviderConfig = config
	return &withSecrets, nil
}

// splitModelProviderSecrets takes the secrets out of a provider config. It
// returns the config without them, and the secrets by field.
func (r *Resolver) splitModelProviderSecrets(providerType rtmodel.ProviderType, config json.RawMessage) (json.RawMessage, map[credential.SecretRole][]byte, error) {
	fields, err := r.providers.SecretFields(providerType)
	if err != nil {
		return nil, nil, err
	}
	return provider.SplitSecrets(config, fields)
}

// storeModelProviderSecrets replaces a provider's stored secrets.
func (r *Resolver) storeModelProviderSecrets(ctx context.Context, id configuration.ModelProviderID, secrets map[credential.SecretRole][]byte) error {
	key := provider.CredentialKey(id.ExternalRepresentation())
	if err := r.credentials.Delete(ctx, key); err != nil {
		return err
	}
	if len(secrets) == 0 {
		return nil
	}
	err := r.credentials.Put(ctx, key, &credential.Credential{Method: provider.CredentialMethod, Secrets: secrets})
	if err != nil {
		return fmt.Errorf("failed to store the model provider's secrets: %w", err)
	}
	return nil
}

// providerEmbeddingParameters returns the embedding parameters that the
// provider type accepts, and an empty list for a type that does not embed.
// ModelProvider and ModelProviderCapabilities both carry the field.
func providerEmbeddingParameters(registry *provider.Registry, providerType rtmodel.ProviderType) ([]model.EmbeddingParameter, error) {
	if !registry.SupportsEmbeddings(providerType) {
		return []model.EmbeddingParameter{}, nil
	}
	params, err := registry.SupportedEmbeddingParameters(providerType)
	if err != nil {
		return nil, err
	}
	return embeddingParametersToGraphQL(params), nil
}

// maxProbeMessage bounds the characters of a probe's message. The message
// can repeat the body of the provider's error response, which can be long.
const maxProbeMessage = 1000

// probeResultFromError converts an error from ProbeModel or ProbeEmbedder to a
// ProfileProbeResult. A validation error is REJECTED, the same as a
// rejection from the provider's API.
func probeResultFromError(err error) *model.ProfileProbeResult {
	if err == nil {
		return &model.ProfileProbeResult{Outcome: model.ProbeOutcomeAccepted}
	}
	message := err.Error()
	if runes := []rune(message); len(runes) > maxProbeMessage {
		message = string(runes[:maxProbeMessage]) + "…"
	}
	outcome := model.ProbeOutcomeRejected
	if errors.Is(err, provider.ErrProbeUnverified) {
		outcome = model.ProbeOutcomeUnverified
	}
	return &model.ProfileProbeResult{Outcome: outcome, Message: &message}
}

// refuseRejectedCredentials probes conf with the provider's API before a
// mutation writes it, and returns an error only when the API rejects conf.
// An unverified result is logged and does not block the write.
func refuseRejectedCredentials(ctx context.Context, registry *provider.Registry, providerType rtmodel.ProviderType, conf json.RawMessage) error {
	err := registry.ProbeCredentials(ctx, providerType, conf)
	if errors.Is(err, provider.ErrProbeUnverified) {
		log.Info(ctx, "credential probe unverified; the configuration saves", "providerType", providerType, "error", err)
		return nil
	}
	return err
}

// refuseRejectedModelProfile probes one profile with the provider's API
// before a mutation writes it, and returns an error only when the API rejects
// the profile. modelProvider can hold a configuration that the same mutation
// has not written yet. An unverified result is logged and does not block the
// write. refuseRejectedEmbeddingProfile is the same for an embedding profile.
func refuseRejectedModelProfile(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider, conf json.RawMessage) error {
	var profile rtmodel.ProfileConfig
	if err := json.Unmarshal(conf, &profile); err != nil {
		return fmt.Errorf("read model profile configuration: %w", err)
	}
	err := registry.ProbeModel(ctx, modelProvider.ProviderType, modelProvider.ProviderConfig, &profile)
	if errors.Is(err, provider.ErrProbeUnverified) {
		log.Info(ctx, "profile probe unverified; the profile saves", "model", profile.Model, "error", err)
		return nil
	}
	return err
}

func refuseRejectedEmbeddingProfile(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider, conf json.RawMessage) error {
	var profile rtmodel.EmbeddingProfileConfig
	if err := json.Unmarshal(conf, &profile); err != nil {
		return fmt.Errorf("read embedding profile configuration: %w", err)
	}
	err := registry.ProbeEmbedder(ctx, modelProvider.ProviderType, modelProvider.ProviderConfig, &profile)
	if errors.Is(err, provider.ErrProbeUnverified) {
		log.Info(ctx, "embedding profile probe unverified; the profile saves", "model", profile.Model, "error", err)
		return nil
	}
	return err
}

// probeConcurrency limits how many profiles one mutation sends to the
// provider's API at the same time. An API that rate-limits a burst answers
// 429. The registry reads a 429 as unverified, so an unlimited burst would
// save every profile unchecked.
const probeConcurrency = 4

func probeProfiles(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider,
	models, embeddings []json.RawMessage,
) error {
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(probeConcurrency)
	for _, conf := range models {
		group.Go(func() error { return refuseRejectedModelProfile(groupCtx, registry, modelProvider, conf) })
	}
	for _, conf := range embeddings {
		group.Go(func() error { return refuseRejectedEmbeddingProfile(groupCtx, registry, modelProvider, conf) })
	}
	return group.Wait()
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
func validatedProfileConfig(registry *provider.Registry, providerType configuration.ModelProviderType,
	in *model.ModelProfileConfigInput,
) (json.RawMessage, error) {
	if in == nil {
		return nil, fmt.Errorf("a model profile needs a configuration")
	}
	conf := profileConfigFromInput(in)
	if err := registry.ValidateProfileConfig(providerType, conf); err != nil {
		return nil, err
	}
	return encodeProfileConfig(conf, "model profile")
}

// modelProfileCreateParams turns what a caller gave into the model profile to
// write.
func modelProfileCreateParams(registry *provider.Registry, providerID configuration.ModelProviderID,
	providerType configuration.ModelProviderType, in *model.NewModelProfile,
) (*configuration.ModelProfileCreateParams, error) {
	conf, err := validatedProfileConfig(registry, providerType, in.Configuration)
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
func modelProfileUpdateParams(registry *provider.Registry, providerType configuration.ModelProviderType,
	in model.UpdateModelProfile,
) (*configuration.ModelProfileUpdateParams, error) {
	params := &configuration.ModelProfileUpdateParams{
		Name:        OptOfOmittable(in.Name),
		Description: OptOfOmittable(in.Description),
		Tags:        tagsOfOmittable(in.Tags),
	}
	if in.Configuration.IsSet() && in.Configuration.Value() != nil {
		conf, err := validatedProfileConfig(registry, providerType, in.Configuration.Value())
		if err != nil {
			return nil, err
		}
		params.ProfileConfig = optional.Of(conf)
	}
	return params, nil
}

// validatedEmbeddingConfig reads an embedding profile input and asks the
// provider to build an embedder over it, which applies the provider's rules.
// The embedder is discarded.
func validatedEmbeddingConfig(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider,
	in *model.EmbeddingProfileConfigInput,
) (json.RawMessage, int, error) {
	if in == nil {
		return nil, 0, fmt.Errorf("an embedding profile needs a configuration")
	}
	if !registry.SupportsEmbeddings(modelProvider.ProviderType) {
		return nil, 0, fmt.Errorf("model provider type %s serves no embedding model", modelProvider.ProviderType)
	}
	conf := embeddingConfigFromInput(in)
	if _, err := registry.NewEmbedder(ctx, modelProvider.ProviderType, modelProvider.ProviderConfig, conf); err != nil {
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
func embeddingProfileCreateParams(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider,
	in *model.NewEmbeddingProfile,
) (*configuration.EmbeddingProfileCreateParams, error) {
	conf, dimensions, err := validatedEmbeddingConfig(ctx, registry, modelProvider, in.Configuration)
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
func embeddingProfileUpdateParams(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider,
	in model.UpdateEmbeddingProfile,
) (*configuration.EmbeddingProfileUpdateParams, error) {
	params := &configuration.EmbeddingProfileUpdateParams{
		Name:        OptOfOmittable(in.Name),
		Description: OptOfOmittable(in.Description),
	}
	if in.Configuration.IsSet() && in.Configuration.Value() != nil {
		conf, dimensions, err := validatedEmbeddingConfig(ctx, registry, modelProvider, in.Configuration.Value())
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
func planModelProviderProfiles(ctx context.Context, registry *provider.Registry, modelProvider *configuration.ModelProvider,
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
	// The profiles the plan sends to the provider's API. The calls run after
	// every entry passes validation, at the end of the function.
	var probeModels, probeEmbeddings []json.RawMessage

	storedModels := make(map[configuration.ModelProfileID]json.RawMessage, len(models))
	for _, held := range models {
		storedModels[held.ID] = held.ProfileConfig
	}
	namedModels := make(map[configuration.ModelProfileID]bool)
	claimModel := func(id configuration.ModelProfileID) error {
		if _, held := storedModels[id]; !held {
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
		params, err := modelProfileUpdateParams(registry, modelProvider.ProviderType, *edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeModels = append(out.changeModels, modelProfileChange{id: edit.ID, params: params})
		if edit.Changes.Probe && params.ProfileConfig.HasValue() && !bytes.Equal(params.ProfileConfig.Value(), storedModels[edit.ID]) {
			probeModels = append(probeModels, params.ProfileConfig.Value())
		}
	}
	for _, profileIn := range in.CreateProfiles.Value() {
		if profileIn == nil {
			return nil, fmt.Errorf("a model profile to write with no fields")
		}
		params, err := modelProfileCreateParams(registry, modelProvider.ID, modelProvider.ProviderType, profileIn)
		if err != nil {
			return nil, err
		}
		out.addModels = append(out.addModels, params)
		if profileIn.Probe {
			probeModels = append(probeModels, params.ProfileConfig)
		}
	}

	storedEmbeddings := make(map[configuration.EmbeddingProfileID]json.RawMessage, len(embeddings))
	for _, held := range embeddings {
		storedEmbeddings[held.ID] = held.ProfileConfig
	}
	namedEmbeddings := make(map[configuration.EmbeddingProfileID]bool)
	claimEmbedding := func(id configuration.EmbeddingProfileID) error {
		if _, held := storedEmbeddings[id]; !held {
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
		params, err := embeddingProfileUpdateParams(ctx, registry, modelProvider, *edit.Changes)
		if err != nil {
			return nil, err
		}
		out.changeEmbeddings = append(out.changeEmbeddings,
			embeddingProfileChange{id: edit.ID, params: params})
		if edit.Changes.Probe && params.ProfileConfig.HasValue() && !bytes.Equal(params.ProfileConfig.Value(), storedEmbeddings[edit.ID]) {
			probeEmbeddings = append(probeEmbeddings, params.ProfileConfig.Value())
		}
	}
	for _, profileIn := range in.CreateEmbeddingProfiles.Value() {
		if profileIn == nil {
			return nil, fmt.Errorf("an embedding profile to write with no fields")
		}
		params, err := embeddingProfileCreateParams(ctx, registry, modelProvider, profileIn)
		if err != nil {
			return nil, err
		}
		out.addEmbeddings = append(out.addEmbeddings, params)
		if profileIn.Probe {
			probeEmbeddings = append(probeEmbeddings, params.ProfileConfig)
		}
	}

	// Call the provider's API only after every entry passes validation.
	// Check the credentials first and alone, so a refused key gives one error
	// and not one rejection for each profile.
	if updatedConfig.HasValue() && in.Probe {
		if err := refuseRejectedCredentials(ctx, registry, modelProvider.ProviderType, modelProvider.ProviderConfig); err != nil {
			return nil, err
		}
	}
	if err := probeProfiles(ctx, registry, modelProvider, probeModels, probeEmbeddings); err != nil {
		return nil, err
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

// createModelProviderPrepared is a provider to create, validated, and checked
// with the provider's API where the input asked.
type createModelProviderPrepared struct {
	providerType      configuration.ModelProviderType
	config            json.RawMessage
	modelProfiles     []*configuration.ModelProfileCreateParams
	embeddingProfiles []*configuration.EmbeddingProfileCreateParams
}

// prepareCreateModelProvider validates the provider and its profiles, and
// checks them with the provider's API, before anything is written. It reads
// nothing stored.
func (r *mutationResolver) prepareCreateModelProvider(ctx context.Context, input model.NewModelProvider) (createModelProviderPrepared, error) {
	var prepared createModelProviderPrepared
	adapter, err := adapterForGraphQL(input.ProviderType)
	if err != nil {
		return prepared, err
	}
	if n := setProviderConfigMembers(input.ProviderConfig); n != 1 {
		return prepared, fmt.Errorf("providerConfig must set exactly one member, got %d", n)
	}
	confSeri, err := adapter.providerConfigFromInput(input.ProviderConfig)
	if err != nil {
		return prepared, err
	}
	providerType := adapter.providerType()
	if err := r.providers.ValidateProviderConfig(providerType, confSeri); err != nil {
		return prepared, err
	}
	prepared.providerType, prepared.config = providerType, confSeri

	// Validate every profile in the input. The placeholder row has no ID; the
	// resolver sets it after the insert.
	placeholder := &configuration.ModelProvider{ProviderType: providerType, ProviderConfig: confSeri}
	// The profiles to check with the provider's API after validation.
	var probeModels, probeEmbeddings []json.RawMessage
	for _, profileIn := range input.Profiles.Value() {
		if profileIn == nil {
			return prepared, fmt.Errorf("a model profile to write with no fields")
		}
		params, err := modelProfileCreateParams(r.providers, placeholder.ID, providerType, profileIn)
		if err != nil {
			return prepared, err
		}
		prepared.modelProfiles = append(prepared.modelProfiles, params)
		if profileIn.Probe {
			probeModels = append(probeModels, params.ProfileConfig)
		}
	}
	for _, embeddingIn := range input.EmbeddingProfiles.Value() {
		if embeddingIn == nil {
			return prepared, fmt.Errorf("an embedding profile to write with no fields")
		}
		params, err := embeddingProfileCreateParams(ctx, r.providers, placeholder, embeddingIn)
		if err != nil {
			return prepared, err
		}
		prepared.embeddingProfiles = append(prepared.embeddingProfiles, params)
		if embeddingIn.Probe {
			probeEmbeddings = append(probeEmbeddings, params.ProfileConfig)
		}
	}

	// Check the credentials before the profiles, so a refused key gives one
	// error and not one rejection for each profile.
	if input.Probe {
		if err := refuseRejectedCredentials(ctx, r.providers, providerType, confSeri); err != nil {
			return prepared, err
		}
	}
	// One rejected profile fails the whole create.
	if err := probeProfiles(ctx, r.providers, placeholder, probeModels, probeEmbeddings); err != nil {
		return prepared, err
	}
	return prepared, nil
}

// updateModelProviderPrepared is what an update of a provider writes: the new
// config, if it gives one, and the plan for the provider's profiles.
type updateModelProviderPrepared struct {
	providerType configuration.ModelProviderType
	config       optional.Optional[json.RawMessage]
	plan         *modelProviderPlan
}

// prepareUpdateModelProvider reads the provider and its profiles, then
// validates the update and plans what it does to the profiles, checking them
// with the provider's API where the input asks. It works out the whole plan
// before anything is written, so an update naming a profile of another
// provider changes nothing.
func (r *mutationResolver) prepareUpdateModelProvider(ctx context.Context, id common.EntityID[configuration.ModelProvider], input model.UpdateModelProvider) (updateModelProviderPrepared, error) {
	var prepared updateModelProviderPrepared
	type stored struct {
		provider   *configuration.ModelProvider
		models     []*configuration.ModelProfile
		embeddings []*configuration.EmbeddingProfile
	}
	read, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (stored, error) {
		provider, err := log.Check(
			r.modelProviderQueries.GetModelProvider(ctx, id),
		).LogError(ctx, "failed to get old model provider")
		if err != nil {
			return stored{}, fmt.Errorf("failed to get model provider: %w", err)
		}
		models, err := log.Check(
			r.modelProfileQueries.GetModelProfilesByProvider(ctx, id),
		).LogError(ctx, "failed to read the model profiles of a provider", "providerID", id)
		if err != nil {
			return stored{}, err
		}
		embeddings, err := log.Check(
			r.embeddingProfileQueries.GetEmbeddingProfilesByProvider(ctx, id),
		).LogError(ctx, "failed to read the embedding profiles of a provider", "providerID", id)
		if err != nil {
			return stored{}, err
		}
		return stored{provider: provider, models: models, embeddings: embeddings}, nil
	})
	if err != nil {
		return prepared, err
	}
	prev, err := r.modelProviderWithSecrets(ctx, read.provider)
	if err != nil {
		return prepared, err
	}
	prepared.providerType = prev.ProviderType

	adapter, err := adapterFor(prev.ProviderType)
	if err != nil {
		return prepared, err
	}
	// An omitted providerConfig, or one set to null, keeps the stored one.
	switch n := setProviderConfigMembers(input.ProviderConfig.Value()); n {
	case 0:
	case 1:
		confSeri, err := adapter.providerConfigFromInput(input.ProviderConfig.Value())
		if err != nil {
			return prepared, err
		}
		if err := r.providers.ValidateProviderConfig(prev.ProviderType, confSeri); err != nil {
			return prepared, err
		}
		prepared.config = optional.Of(confSeri)
	default:
		return prepared, fmt.Errorf("providerConfig must set at most one member, got %d", n)
	}

	prepared.plan, err = planModelProviderProfiles(ctx, r.providers, prev, prepared.config, read.models, read.embeddings, input)
	return prepared, err
}

// storedModelProvider reads a provider in a transaction of its own, with its
// secrets put back in its config.
func (r *Resolver) storedModelProvider(ctx context.Context, id configuration.ModelProviderID) (*configuration.ModelProvider, error) {
	stored, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.ModelProvider, error) {
		return log.Check(
			r.modelProviderQueries.GetModelProvider(ctx, id),
		).LogError(ctx, "failed to get model provider", "providerID", id)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get model provider: %w", err)
	}
	return r.modelProviderWithSecrets(ctx, stored)
}

// createModelProfilePrepared is a model profile to write, checked with the
// provider's API where the input asked.
type createModelProfilePrepared struct {
	params *configuration.ModelProfileCreateParams
}

func (r *mutationResolver) prepareCreateModelProfile(ctx context.Context, providerID common.EntityID[configuration.ModelProvider], input model.NewModelProfile) (createModelProfilePrepared, error) {
	modelProvider, err := r.storedModelProvider(ctx, providerID)
	if err != nil {
		return createModelProfilePrepared{}, err
	}
	params, err := modelProfileCreateParams(r.providers, providerID, modelProvider.ProviderType, &input)
	if err != nil {
		return createModelProfilePrepared{}, err
	}
	if input.Probe {
		if err := refuseRejectedModelProfile(ctx, r.providers, modelProvider, params.ProfileConfig); err != nil {
			return createModelProfilePrepared{}, err
		}
	}
	return createModelProfilePrepared{params: params}, nil
}

// updateModelProfilePrepared is a change to a model profile, checked with the
// provider's API where the input asked and the configuration changes.
type updateModelProfilePrepared struct {
	params *configuration.ModelProfileUpdateParams
}

func (r *mutationResolver) prepareUpdateModelProfile(ctx context.Context, id common.EntityID[configuration.ModelProfile], input model.UpdateModelProfile) (updateModelProfilePrepared, error) {
	profile, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return log.Check(
			r.modelProfileQueries.GetModelProfile(ctx, id),
		).LogError(ctx, "failed to get model profile", "modelProfileID", id)
	})
	if err != nil {
		return updateModelProfilePrepared{}, err
	}
	params, err := modelProfileUpdateParams(r.providers, profile.ProviderType, input)
	if err != nil {
		return updateModelProfilePrepared{}, err
	}
	// The profile row also carries the provider's type and configuration,
	// so no read of the provider is necessary.
	if input.Probe && params.ProfileConfig.HasValue() && !bytes.Equal(params.ProfileConfig.Value(), profile.ProfileConfig) {
		owner, err := r.modelProviderWithSecrets(ctx, &configuration.ModelProvider{ID: profile.ProviderID, ProviderType: profile.ProviderType, ProviderConfig: profile.ProviderConfig})
		if err != nil {
			return updateModelProfilePrepared{}, err
		}
		if err := refuseRejectedModelProfile(ctx, r.providers, owner, params.ProfileConfig.Value()); err != nil {
			return updateModelProfilePrepared{}, err
		}
	}
	return updateModelProfilePrepared{params: params}, nil
}

// createEmbeddingProfilePrepared is an embedding profile to write, checked
// with the provider's API where the input asked.
type createEmbeddingProfilePrepared struct {
	params *configuration.EmbeddingProfileCreateParams
}

func (r *mutationResolver) prepareCreateEmbeddingProfile(ctx context.Context, providerID common.EntityID[configuration.ModelProvider], input model.NewEmbeddingProfile) (createEmbeddingProfilePrepared, error) {
	modelProvider, err := r.storedModelProvider(ctx, providerID)
	if err != nil {
		return createEmbeddingProfilePrepared{}, err
	}
	params, err := embeddingProfileCreateParams(ctx, r.providers, modelProvider, &input)
	if err != nil {
		return createEmbeddingProfilePrepared{}, err
	}
	if input.Probe {
		if err := refuseRejectedEmbeddingProfile(ctx, r.providers, modelProvider, params.ProfileConfig); err != nil {
			return createEmbeddingProfilePrepared{}, err
		}
	}
	return createEmbeddingProfilePrepared{params: params}, nil
}

// updateEmbeddingProfilePrepared is a change to an embedding profile, checked
// with the provider's API where the input asked and the configuration
// changes.
type updateEmbeddingProfilePrepared struct {
	params *configuration.EmbeddingProfileUpdateParams
}

func (r *mutationResolver) prepareUpdateEmbeddingProfile(ctx context.Context, id common.EntityID[configuration.EmbeddingProfile], input model.UpdateEmbeddingProfile) (updateEmbeddingProfilePrepared, error) {
	profile, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return log.Check(
			r.embeddingProfileQueries.GetEmbeddingProfile(ctx, id),
		).LogError(ctx, "failed to get embedding profile", "embeddingProfileID", id)
	})
	if err != nil {
		return updateEmbeddingProfilePrepared{}, err
	}
	owner, err := r.storedModelProvider(ctx, profile.ProviderID)
	if err != nil {
		return updateEmbeddingProfilePrepared{}, err
	}
	params, err := embeddingProfileUpdateParams(ctx, r.providers, owner, input)
	if err != nil {
		return updateEmbeddingProfilePrepared{}, err
	}
	if input.Probe && params.ProfileConfig.HasValue() && !bytes.Equal(params.ProfileConfig.Value(), profile.ProfileConfig) {
		if err := refuseRejectedEmbeddingProfile(ctx, r.providers, owner, params.ProfileConfig.Value()); err != nil {
			return updateEmbeddingProfilePrepared{}, err
		}
	}
	return updateEmbeddingProfilePrepared{params: params}, nil
}
