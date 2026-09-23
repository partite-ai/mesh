package runtime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
	"github.com/partite-ai/optional"
)

type modelSet struct {
	rules []*remotestore.ModelSelectionRule
}

func (m *modelSet) ModelFor(ctx context.Context, complexity model.Complexity, tags map[string]string) model.Model {
	for _, rule := range m.rules {
		if rule.Complexity.HasValue() && rule.Complexity.Value().ToModelComplexity() != complexity {
			continue
		}
		if len(rule.MatchTags) > 0 {
			matched := true
			for k, v := range rule.MatchTags {
				if val, ok := tags[k]; !ok || val != v {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}

		return modelFromProfile(ctx, rule)
	}

	return &errorModel{
		e: fmt.Errorf("unknown complexity level: %v", complexity),
	}
}

type ModelSetOverrideRule struct {
	Profile    *configuration.ModelProfile
	Complexity optional.Optional[model.Complexity]
	MatchTags  map[string]string
}

func modelFromProfile(ctx context.Context, rule *remotestore.ModelSelectionRule) model.Model {
	held, err := modelFor(ctx, rule.ProviderType, rule.ProviderConfig, rule.ProfileConfig)
	if err != nil {
		return &errorModel{e: err}
	}
	return held
}

// modelFor builds the model of one provider type from the configuration of the
// provider and of the profile, as the cloud stated them.
func modelFor(
	ctx context.Context,
	providerType remotestore.ModelProviderType,
	rawProviderConfig json.RawMessage,
	rawProfileConfig json.RawMessage,
) (model.Model, error) {
	switch providerType {
	case remotestore.ModelProviderTypeAnthropic:
		var providerConfig anthropic.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig anthropic.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return anthropic.NewModel(&providerConfig, &profileConfig), nil
	case remotestore.ModelProviderTypeOpenAI:
		var providerConfig openai.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return openai.NewModel(&providerConfig, &profileConfig), nil
	case remotestore.ModelProviderTypeOpenAICompatible:
		var providerConfig openaicompatible.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return openaicompatible.NewModel(&providerConfig, &profileConfig), nil
	case remotestore.ModelProviderTypeGoogleGenAI:
		var providerConfig google.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig google.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		held, err := google.NewModel(ctx, &providerConfig, &profileConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create Google GenAI model: %w", err)
		}
		return held, nil
	}
	return nil, fmt.Errorf("unsupported model provider type: %v", providerType)
}

type errorModel struct {
	e error
}

func (e *errorModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, e.e
}

func (e *errorModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	return nil, e.e
}
