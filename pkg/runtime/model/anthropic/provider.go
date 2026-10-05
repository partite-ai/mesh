package anthropic

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/optional"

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
	provider.Register[*ModelProviderConfig](anthropicProvider{})
}

// supportedParameters is the provider-level list. temperature, topP, and
// topK stay on it because models released before Claude Opus 4.7 accept
// them; parametersFor drops them for later models.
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
func (anthropicProvider) SupportedParameters() []model.Parameter { return supportedParameters }
func (anthropicProvider) SecretFields() []string                 { return []string{"apiKey"} }

// ValidateProfile requires maxTokens: the Messages API does not accept a
// request without it. It also holds reasoningEffort to the documented set,
// and the thinking settings to what the model accepts.
func (anthropicProvider) ValidateProfile(profile *model.ProfileConfig) error {
	if !profile.MaxTokens.HasValue() {
		return errors.New("an Anthropic profile needs maxTokens")
	}
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("Anthropic does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	return validateThinking(profile)
}

func (p anthropicProvider) opts() []option.RequestOption {
	if p.baseURL == "" {
		return nil
	}
	return []option.RequestOption{option.WithBaseURL(p.baseURL)}
}

func (p anthropicProvider) NewModel(_ context.Context, c *ModelProviderConfig, profile *model.ProfileConfig) (model.Model, error) {
	return newModel(c, profile, p.opts()...), nil
}

// samplingCutoff is the created_at the Models API reports for Claude Opus
// 4.7 (two days before the announced release). Models with a created_at on
// or after it return a 400 error for a non-default temperature, topP, or
// topK. The Models API has no capability field for sampling, so created_at
// is the only signal. A created_at set to the epoch, which the API uses
// when the release date is unknown, counts as before the cutoff.
// TestSamplingCutoffAgainstTheRealAPI checks the value against the service.
var samplingCutoff = time.Date(2026, time.April, 14, 0, 0, 0, 0, time.UTC)

// parametersFor is the provider list narrowed by what the Models API reports
// for one model: temperature, topP, and topK need a release date before
// samplingCutoff, thinkingBudgetTokens needs thinking of type "enabled",
// thinkingType and thinkingDisplay need thinking, and reasoningEffort needs
// the effort capability.
func parametersFor(info anthropic.ModelInfo) []model.Parameter {
	out := make([]model.Parameter, 0, len(supportedParameters))
	for _, parameter := range supportedParameters {
		switch parameter {
		case model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK:
			if !info.CreatedAt.Before(samplingCutoff) {
				continue
			}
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

// ListModels reads the Models API. Each entry carries the model's maximum
// output tokens as the prefill for maxTokens, the effort a request sends by
// default as the prefill for reasoningEffort, and the parameters from
// parametersFor.
func (p anthropicProvider) ListModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ModelInfo, error) {
	client := anthropic.NewClient(append([]option.RequestOption{option.WithAPIKey(c.ApiKey)}, p.opts()...)...)
	var out []provider.ModelInfo
	pager := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pager.Next() {
		info := pager.Current()
		modelInfo := provider.ModelInfo{
			ID:                  info.ID,
			DisplayName:         info.DisplayName,
			SupportedParameters: parametersFor(info),
		}
		if info.MaxTokens > 0 {
			modelInfo.Defaults.MaxTokens = optional.Of(int(info.MaxTokens))
		}
		if info.Capabilities.Effort.Supported {
			modelInfo.Defaults.ReasoningEffort = optional.Of(defaultReasoningEffort)
		}
		out = append(out, modelInfo)
	}
	if err := pager.Err(); err != nil {
		return nil, fmt.Errorf("list Anthropic models: %w", err)
	}
	return out, nil
}
