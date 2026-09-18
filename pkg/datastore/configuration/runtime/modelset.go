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
	switch row.ModelProviderType {
	case configuration.ModelProviderTypeAnthropic:
		var providerConfig anthropic.ModelProviderConfig
		if err := json.Unmarshal(row.ModelProviderConfig, &providerConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal provider config: %w", err),
			}
		}
		var profileConfig anthropic.ModelProfileConfig
		if err := json.Unmarshal(row.ModelProfileConfig, &profileConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal profile config: %w", err),
			}
		}
		return anthropic.NewModel(&providerConfig, &profileConfig)
	case configuration.ModelProviderTypeOpenAI:
		var providerConfig openai.ModelProviderConfig
		if err := json.Unmarshal(row.ModelProviderConfig, &providerConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal provider config: %w", err),
			}
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(row.ModelProfileConfig, &profileConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal profile config: %w", err),
			}
		}
		return openai.NewModel(&providerConfig, &profileConfig)
	case configuration.ModelProviderTypeOpenAICompatible:
		var providerConfig openaicompatible.ModelProviderConfig
		if err := json.Unmarshal(row.ModelProviderConfig, &providerConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal provider config: %w", err),
			}
		}
		var profileConfig openai.ModelProfileConfig
		if err := json.Unmarshal(row.ModelProfileConfig, &profileConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal profile config: %w", err),
			}
		}

		return openaicompatible.NewModel(&providerConfig, &profileConfig)
	case configuration.ModelProviderTypeGoogleGenAI:
		var providerConfig google.ModelProviderConfig
		if err := json.Unmarshal(row.ModelProviderConfig, &providerConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal provider config: %w", err),
			}
		}
		var profileConfig google.ModelProfileConfig
		if err := json.Unmarshal(row.ModelProfileConfig, &profileConfig); err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to unmarshal profile config: %w", err),
			}
		}
		m, err := google.NewModel(ctx, &providerConfig, &profileConfig)
		if err != nil {
			return &errorModel{
				e: fmt.Errorf("failed to create Google GenAI model: %w", err),
			}
		}
		return m
	}

	return &errorModel{
		e: fmt.Errorf("unsupported model provider type: %v", row.ModelProviderType),
	}
}

type errorModel struct {
	e error
}

func (e *errorModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, e.e
}

func (e *errorModel) HandleRequest(ctx context.Context, input []model.MessagePart) ([]model.ModelResponsePart, error) {
	return nil, e.e
}
