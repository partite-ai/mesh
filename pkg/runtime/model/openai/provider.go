package openai

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// openAIProvider serves the OpenAI API. baseURL is empty in the binary and
// set by tests to an httptest server.
type openAIProvider struct {
	baseURL string
}

var (
	_ provider.Provider[*ModelProviderConfig]          = openAIProvider{}
	_ provider.EmbeddingProvider[*ModelProviderConfig] = openAIProvider{}
)

func init() {
	provider.Register(openAIProvider{})
	provider.RegisterEmbedding(openAIProvider{})
}

var supportedParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterReasoningEffort,
	model.ParameterThinkingDisplay,
}

// acceptedEfforts are the values the reasoning guide lists. Which values a
// given model accepts is per model; openai-go v1.12.0 names only three
// constants, so the model sends the string as given.
var acceptedEfforts = []model.ReasoningEffort{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func (openAIProvider) Type() model.ProviderType               { return model.ProviderTypeOpenAI }
func (openAIProvider) SupportedParameters() []model.Parameter { return supportedParameters }

// SupportedEmbeddingParameters is empty: the embeddings endpoint has no
// task type, and NewEmbedder rejects a profile that sets one.
func (openAIProvider) SupportedEmbeddingParameters() []model.EmbeddingParameter {
	return []model.EmbeddingParameter{}
}

const (
	thinkingDisplaySummarized model.ThinkingDisplay = "summarized"
	thinkingDisplayOmitted    model.ThinkingDisplay = "omitted"
)

// acceptedThinkingDisplays are the displays OpenAI has: reasoning summaries,
// or none. Messages the model writes between tool calls come back as text
// either way.
var acceptedThinkingDisplays = []model.ThinkingDisplay{thinkingDisplaySummarized, thinkingDisplayOmitted}

// ValidateProfile holds reasoningEffort and thinkingDisplay to the accepted
// sets. A reasoning model rejects temperature and topP at every effort but
// none. An unset effort passes here: the default effort differs by model,
// none on gpt-5.1 and later, and the profile probe asks the API.
func (openAIProvider) ValidateProfile(profile *model.ProfileConfig) error {
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("OpenAI does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	if profile.ThinkingDisplay.HasValue() && !slices.Contains(acceptedThinkingDisplays, profile.ThinkingDisplay.Value()) {
		return fmt.Errorf("OpenAI does not accept thinkingDisplay %q; accepted: %v", profile.ThinkingDisplay.Value(), acceptedThinkingDisplays)
	}
	if !isReasoningModel(profile.Model) {
		if profile.ThinkingDisplay.HasValue() {
			return fmt.Errorf("%s does not reason, so it does not accept thinkingDisplay", profile.Model)
		}
		return nil
	}
	if profile.ReasoningEffort.HasValue() && profile.ReasoningEffort.Value() != "none" && (profile.Temperature.HasValue() || profile.TopP.HasValue()) {
		return fmt.Errorf("%s accepts temperature and topP only at reasoningEffort none", profile.Model)
	}
	return nil
}

// nonReasoningModels are the chat models that do not reason, by the start of
// their IDs. Models released later are assumed to reason.
var nonReasoningModels = []string{"gpt-3", "gpt-4", "chatgpt-", "gpt-5-chat"}

func isReasoningModel(modelID string) bool {
	modelID = baseModelID(modelID)
	for _, prefix := range nonReasoningModels {
		if strings.HasPrefix(modelID, prefix) {
			return false
		}
	}
	return true
}

// baseModelID is the model a fine-tuned model was tuned from, which is what
// it reasons, caches and is listed like. A fine-tuned ID is
// ft:<base>:<organization>:<suffix>:<id>, with a checkpoint after that when it
// names one. Any other ID is its own base.
func baseModelID(modelID string) string {
	tuned, ok := strings.CutPrefix(modelID, "ft:")
	if !ok {
		return modelID
	}
	base, _, _ := strings.Cut(tuned, ":")
	return base
}

// clientOptions builds the options for a client. openai.NewClient first
// applies defaults read from OPENAI_API_KEY, OPENAI_ORG_ID, OPENAI_PROJECT_ID,
// and OPENAI_BASE_URL. Those values belong to whoever runs the binary, not to
// the configured provider. The options run after the defaults, so they delete
// the organization and project headers, pin the base URL, and set the
// configured key over the environment one.
func (p openAIProvider) clientOptions(apiKey string) []option.RequestOption {
	baseURL := option.WithEnvironmentProduction()
	if p.baseURL != "" {
		baseURL = option.WithBaseURL(p.baseURL)
	}
	return []option.RequestOption{
		option.WithHeaderDel("OpenAI-Organization"),
		option.WithHeaderDel("OpenAI-Project"),
		baseURL,
		option.WithAPIKey(apiKey),
		option.WithHTTPClient(&http.Client{Transport: httptransport.Shared}),
	}
}

func (p openAIProvider) NewModel(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return newModel(profile, options, p.clientOptions(apiKey)...), nil
}

func (p openAIProvider) NewEmbedder(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return newEmbedder(profile, p.clientOptions(apiKey)...)
}

func (p openAIProvider) list(ctx context.Context, secrets provider.Secrets, keep func(string) bool) ([]provider.ProviderModel, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	client := openai.NewClient(p.clientOptions(apiKey)...)
	var out []provider.ProviderModel
	pager := client.Models.ListAutoPaging(ctx)
	for pager.Next() {
		id := pager.Current().ID
		if keep(id) {
			out = append(out, provider.ProviderModel{ID: id, DisplayName: id})
		}
	}
	if err := pager.Err(); err != nil {
		return nil, fmt.Errorf("list OpenAI models: %w", err)
	}
	return out, nil
}

// ListModels lists the chat models. A reasoning model accepts every
// thinking display, and a model that does not reason accepts none.
func (p openAIProvider) ListModels(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	out, err := p.list(ctx, secrets, isChatModel)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].ThinkingDisplays = []model.ThinkingDisplay{}
		if isReasoningModel(out[i].ID) {
			out[i].ThinkingDisplays = slices.Clone(acceptedThinkingDisplays)
		}
	}
	return out, nil
}

func (p openAIProvider) ListEmbeddingModels(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	return p.list(ctx, secrets, isEmbeddingModel)
}
