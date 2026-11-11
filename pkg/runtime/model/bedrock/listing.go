package bedrock

import (
	"context"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// converseParameters are the parameters that the Converse API accepts for
// every model that is not a Claude model.
var converseParameters = []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature, model.ParameterTopP}

// ListModels lists the chat models that the account can call.
func (p bedrockProvider) ListModels(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	return p.list(ctx, c, secrets, false)
}

// ListEmbeddingModels lists the embedding models that the account can call.
func (p bedrockProvider) ListEmbeddingModels(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	return p.list(ctx, c, secrets, true)
}

func (p bedrockProvider) list(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets, embeddings bool) ([]provider.ProviderModel, error) {
	creds, err := readCredentials(ctx, c, secrets)
	if err != nil {
		return nil, err
	}
	client := p.controlClient(creds)
	models, err := client.ListFoundationModels(ctx, &bedrock.ListFoundationModelsInput{})
	if err != nil {
		return nil, awsError(err)
	}
	system, err := listProfiles(ctx, client, types.InferenceProfileTypeSystemDefined)
	if err != nil {
		return nil, awsError(err)
	}
	application, err := listProfiles(ctx, client, types.InferenceProfileTypeApplication)
	if err != nil {
		return nil, awsError(err)
	}
	return buildListing(ctx, models.ModelSummaries, system, application, embeddings), nil
}

func listProfiles(ctx context.Context, client *bedrock.Client, kind types.InferenceProfileType) ([]types.InferenceProfileSummary, error) {
	var profiles []types.InferenceProfileSummary
	pages := bedrock.NewListInferenceProfilesPaginator(client, &bedrock.ListInferenceProfilesInput{TypeEquals: kind})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, page.InferenceProfileSummaries...)
	}
	return profiles, nil
}

// buildListing turns the API listings into provider models. A profile takes
// the foundation model of the first model it copies, and is dropped if that
// model is not listed.
func buildListing(ctx context.Context, foundation []types.FoundationModelSummary, system, application []types.InferenceProfileSummary, embeddings bool) []provider.ProviderModel {
	byID := make(map[string]types.FoundationModelSummary, len(foundation))
	for _, m := range foundation {
		byID[aws.ToString(m.ModelId)] = m
	}

	var out []provider.ProviderModel
	for _, m := range foundation {
		if wanted(m, embeddings) && slices.Contains(m.InferenceTypesSupported, types.InferenceTypeOnDemand) {
			id := aws.ToString(m.ModelId)
			out = append(out, newEntry(id, aws.ToString(m.ModelName), "", id, embeddings))
		}
	}
	for _, profile := range system {
		if m, ok := profileModel(profile, byID); ok && wanted(m, embeddings) {
			id := aws.ToString(profile.InferenceProfileId)
			out = append(out, newEntry(id, aws.ToString(profile.InferenceProfileName), "", id, embeddings))
		}
	}
	for _, profile := range application {
		m, ok := profileModel(profile, byID)
		if !ok || !wanted(m, embeddings) {
			continue
		}
		arn := aws.ToString(profile.InferenceProfileArn)
		name := aws.ToString(m.ModelName) + " (" + aws.ToString(profile.InferenceProfileName) + ")"
		catalogID := baseModelIDFor(ctx, arn, modelARNs(profile.Models), system)
		out = append(out, newEntry(arn, name, catalogID, aws.ToString(m.ModelId), embeddings))
	}
	return out
}

// wanted reports whether a foundation model is current and has the kind of
// output that the listing wants.
func wanted(m types.FoundationModelSummary, embeddings bool) bool {
	modality := types.ModelModalityText
	if embeddings {
		modality = types.ModelModalityEmbedding
	}
	if m.ModelLifecycle != nil && m.ModelLifecycle.Status == types.FoundationModelLifecycleStatusLegacy {
		return false
	}
	return slices.Contains(m.OutputModalities, modality) && familyOf(aws.ToString(m.ModelId)).embeds() == embeddings
}

// profileModel finds the foundation model of the first model that a profile
// copies. It reports false if the profile copies no model or the foundation
// listing does not have the model.
func profileModel(profile types.InferenceProfileSummary, byID map[string]types.FoundationModelSummary) (types.FoundationModelSummary, bool) {
	arns := modelARNs(profile.Models)
	if len(arns) == 0 {
		return types.FoundationModelSummary{}, false
	}
	m, ok := byID[foundationModelID(arns[0])]
	return m, ok
}

// newEntry builds one listing entry. foundationID is the foundation model ID
// that decides the API family and the Claude model rules.
func newEntry(id, displayName, catalogID, foundationID string, embeddings bool) provider.ProviderModel {
	entry := provider.ProviderModel{ID: id, DisplayName: displayName, CatalogID: catalogID}
	if embeddings {
		return entry
	}
	switch {
	case IsClaude(foundationID):
		rules := anthropic.RulesFor(anthropicModelID(foundationID))
		entry.SupportedParameters = anthropic.SupportedParameters()
		entry.ThinkingTypes = rules.ThinkingTypes()
		entry.ThinkingDisplays = rules.ThinkingDisplays()
	default:
		entry.SupportedParameters = slices.Clone(converseParameters)
		entry.ThinkingTypes = []model.ThinkingType{}
		entry.ThinkingDisplays = []model.ThinkingDisplay{}
	}
	return entry
}
