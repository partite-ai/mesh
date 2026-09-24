package openaicompatible

import (
	"context"
	"fmt"
	"net/url"

	"github.com/openai/openai-go"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// ChatParameters are the parameters the chat completions protocol carries.
// thinkingBudgetTokens has no field, so it is absent.
var ChatParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterTopK,
	model.ParameterReasoningEffort,
}

// ListChatModels calls GET {baseURL}/models and returns one entry per id. The
// display name is the id; the protocol carries no other name.
func ListChatModels(ctx context.Context, baseURL, apiKey string) ([]provider.ModelInfo, error) {
	client := openai.NewClient(clientOptions(baseURL, apiKey)...)

	var out []provider.ModelInfo
	pager := client.Models.ListAutoPaging(ctx)
	for pager.Next() {
		m := pager.Current()
		out = append(out, provider.ModelInfo{ID: m.ID, DisplayName: m.ID})
	}
	if err := pager.Err(); err != nil {
		parsed, parseErr := url.Parse(baseURL)
		if parseErr != nil {
			return nil, fmt.Errorf("list models at the configured URL: %w", err)
		}
		return nil, fmt.Errorf("list models at %s: %w", parsed.Redacted(), err)
	}
	return out, nil
}
