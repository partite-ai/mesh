package runtime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
)

type ModelSet struct {
	rules []*configuration.ModelSetRule
}

func NewModelSet(rules []*configuration.ModelSetRule) *ModelSet {
	return &ModelSet{rules: rules}
}

func (m *ModelSet) ModelFor(ctx context.Context, complexity model.Complexity, tags map[string]string) model.Model {
	for _, rule := range m.rules {
		if rule.Complexity.HasValue() && rule.Complexity.Value() != complexity {
			continue
		}
		if len(rule.MatchTags) > 0 {
			matched := true
			for _, t := range rule.MatchTags {
				if val, ok := tags[t.Name]; !ok || val != t.Value {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}

		return modelFromRule(ctx, rule)
	}

	return &errorModel{
		e: fmt.Errorf("unknown complexity level: %v", complexity),
	}
}

func modelFromRule(ctx context.Context, row *configuration.ModelSetRule) model.Model {
	held, err := modelFor(ctx, row.ModelProviderType, row.ModelProviderConfig, row.ModelProfileConfig)
	if err != nil {
		return &errorModel{e: err}
	}
	return held
}

func modelFor(
	ctx context.Context,
	providerType configuration.ModelProviderType,
	rawProviderConfig json.RawMessage,
	rawProfileConfig json.RawMessage,
) (model.Model, error) {
	switch providerType {
	case configuration.ModelProviderTypeAnthropic:
		var providerConfig anthropic.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig anthropic.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return anthropic.NewModel(&providerConfig, &profileConfig), nil
	case configuration.ModelProviderTypeOpenAI:
		var providerConfig openai.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return openai.NewModel(&providerConfig, &profileConfig), nil
	case configuration.ModelProviderTypeOpenAICompatible:
		var providerConfig openaicompatible.ModelProviderConfig
		if err := json.Unmarshal(rawProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(rawProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal profile config: %w", err)
		}
		return openaicompatible.NewModel(&providerConfig, &profileConfig), nil
	case configuration.ModelProviderTypeGoogleGenAI:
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
