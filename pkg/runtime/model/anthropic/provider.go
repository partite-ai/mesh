package anthropic

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// anthropicProvider serves the Messages API. baseURL is empty in the binary
// and set by tests to an httptest server.
type anthropicProvider struct {
	baseURL string
}

var _ provider.Provider[*ModelProviderConfig] = anthropicProvider{}

func init() {
	provider.Register(anthropicProvider{})
}

// supportedParameters is the provider-level list. temperature, topP, and
// topK stay on it for every model: the Models API does not say which
// models reject them.
var supportedParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterTopK,
	model.ParameterThinkingBudgetTokens,
	model.ParameterReasoningEffort,
	model.ParameterThinkingType,
	model.ParameterThinkingDisplay,
}

// acceptedEfforts are the output_config.effort levels the Messages API
// documents. Which levels a given model accepts is per model.
var acceptedEfforts = []model.ReasoningEffort{"low", "medium", "high", "xhigh", "max"}

func (anthropicProvider) Type() model.ProviderType               { return model.ProviderTypeAnthropic }
func (anthropicProvider) SupportedParameters() []model.Parameter { return SupportedParameters() }

// SupportedParameters returns a copy of the provider-level parameter list.
func SupportedParameters() []model.Parameter { return slices.Clone(supportedParameters) }

// Rules hold the per-model checks of one Claude model ID.
type Rules struct{ modelID string }

func RulesFor(modelID string) Rules { return Rules{modelID: modelID} }

// ThinkingTypes returns the thinking types that the model accepts.
func (r Rules) ThinkingTypes() []model.ThinkingType { return thinkingTypesFor(r.modelID) }

// ThinkingDisplays returns the thinking displays that the model accepts.
func (r Rules) ThinkingDisplays() []model.ThinkingDisplay { return thinkingDisplaysFor(r.modelID) }

// TakesToolChanges reports whether the model takes tools added
// mid-conversation.
func (r Rules) TakesToolChanges() bool { return takesToolChanges(r.modelID) }

// Validate requires maxTokens: the Messages API does not accept a request
// without it. It also holds reasoningEffort to the documented set, and the
// thinking settings to what the model accepts.
func (r Rules) Validate(profile *model.ProfileConfig) error {
	if !profile.MaxTokens.HasValue() {
		return errors.New("an Anthropic profile needs maxTokens")
	}
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("Anthropic does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	return r.validateThinking(profile)
}

func (anthropicProvider) ValidateProfile(profile *model.ProfileConfig) error {
	return RulesFor(profile.Model).Validate(profile)
}

func (p anthropicProvider) opts() []option.RequestOption {
	if p.baseURL == "" {
		return nil
	}
	return []option.RequestOption{option.WithBaseURL(p.baseURL)}
}

func (p anthropicProvider) NewModel(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	return newModel(apiKey, profile, options, p.opts()...), nil
}

// parametersFor is the provider list narrowed by what the Models API reports
// for one model: thinkingBudgetTokens needs thinking of type "enabled",
// thinkingType and thinkingDisplay need thinking, and reasoningEffort needs
// the effort capability. The API has no capability field for sampling, so
// temperature, topP, and topK stay. A model that rejects them fails the
// profile probe when a profile sets one.
func parametersFor(info anthropic.ModelInfo) []model.Parameter {
	out := make([]model.Parameter, 0, len(supportedParameters))
	for _, parameter := range supportedParameters {
		switch parameter {
		case model.ParameterThinkingBudgetTokens:
			if !info.Capabilities.Thinking.Types.Enabled.Supported {
				continue
			}
		case model.ParameterThinkingType, model.ParameterThinkingDisplay:
			if !info.Capabilities.Thinking.Supported {
				continue
			}
		case model.ParameterReasoningEffort:
			if !info.Capabilities.Effort.Supported {
				continue
			}
		}
		out = append(out, parameter)
	}
	return out
}

// thinkingTypesListed is thinkingTypesFor less the types the Models API
// says the model rejects. A model that does not think accepts none.
func thinkingTypesListed(info anthropic.ModelInfo) []model.ThinkingType {
	if !info.Capabilities.Thinking.Supported {
		return []model.ThinkingType{}
	}
	return slices.DeleteFunc(thinkingTypesFor(info.ID), func(t model.ThinkingType) bool {
		switch t {
		case thinkingTypeAdaptive:
			return !info.Capabilities.Thinking.Types.Adaptive.Supported
		case thinkingTypeEnabled:
			return !info.Capabilities.Thinking.Types.Enabled.Supported
		}
		return false
	})
}

// thinkingDisplaysListed is thinkingDisplaysFor, or none for a model that
// does not think.
func thinkingDisplaysListed(info anthropic.ModelInfo) []model.ThinkingDisplay {
	if !info.Capabilities.Thinking.Supported {
		return []model.ThinkingDisplay{}
	}
	return thinkingDisplaysFor(info.ID)
}

// ListModels reads the Models API. Each entry carries the parameters from
// parametersFor and the thinking values from thinkingTypesListed and
// thinkingDisplaysListed. The API's max_tokens field is the model's output
// limit, not a default, so ListModels does not read it.
func (p anthropicProvider) ListModels(ctx context.Context, _ *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	client := newClient(apiKey, p.opts()...)
	var out []provider.ProviderModel
	pager := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pager.Next() {
		info := pager.Current()
		out = append(out, provider.ProviderModel{
			ID:                  info.ID,
			DisplayName:         info.DisplayName,
			SupportedParameters: parametersFor(info),
			ThinkingTypes:       thinkingTypesListed(info),
			ThinkingDisplays:    thinkingDisplaysListed(info),
		})
	}
	if err := pager.Err(); err != nil {
		return nil, fmt.Errorf("list Anthropic models: %w", err)
	}
	return out, nil
}
