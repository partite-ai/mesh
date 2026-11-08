package openaicompatible

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
// display name is the id; the protocol carries no other name. A nil
// httpClient uses the SDK's client.
func ListChatModels(ctx context.Context, baseURL, apiKey string, httpClient *http.Client) ([]provider.ProviderModel, error) {
	client := openai.NewClient(clientOptions(baseURL, apiKey, httpClient)...)

	var out []provider.ProviderModel
	pager := client.Models.ListAutoPaging(ctx)
	for pager.Next() {
		m := pager.Current()
		out = append(out, provider.ProviderModel{ID: m.ID, DisplayName: m.ID})
	}
	if err := pager.Err(); err != nil {
		// The chat completions protocol does not require a models route,
		// so a 404 means that the server has none. Format the SDK error
		// with %v, not %w, to keep its HTTP status out of the chain. Then
		// ProbeCredentials does not read the 404 as a refusal of the
		// credentials.
		var apiErr *openai.Error
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			err = fmt.Errorf("%w: %v", provider.ErrNoModelListing, err)
		}
		parsed, parseErr := url.Parse(baseURL)
		if parseErr != nil {
			return nil, fmt.Errorf("list models at the configured URL: %w", err)
		}
		return nil, fmt.Errorf("list models at %s: %w", parsed.Redacted(), err)
	}
	return out, nil
}
