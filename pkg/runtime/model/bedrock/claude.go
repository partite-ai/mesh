package bedrock

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
)

// claudeModel serves a Claude model through the Anthropic model of mesh. The
// client sends each request to bedrock-runtime.
type claudeModel struct {
	*anthropic.AnthropicModel
}

func newClaudeModel(client anthropicsdk.Client, profile *model.ProfileConfig, options model.ModelOptions, baseModelID string) model.Model {
	return claudeModel{anthropic.NewModel(client, anthropic.RulesFor(anthropicModelID(baseModelID)), profile, options)}
}

func (m claudeModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	parts, err := m.AnthropicModel.HandleRequest(ctx, request)
	return parts, streamError(err)
}

// streamError marks retryable Bedrock failures. The Bedrock middleware of the
// Anthropic SDK reports a stream exception only as the text "received
// exception <type>: <message>".
func streamError(err error) error {
	var modelErr model.ModelError
	if err == nil || errors.As(err, &modelErr) {
		return err
	}
	var apiErr *anthropicsdk.Error
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusRequestTimeout || apiErr.StatusCode == http.StatusFailedDependency) {
		return model.NewProviderError(err)
	}
	_, rest, ok := strings.Cut(err.Error(), "received exception ")
	if !ok {
		return err
	}
	name, _, _ := strings.Cut(rest, ":")
	switch name {
	case "throttlingException":
		return model.NewRateLimitError(err, time.Now().Add(10*time.Second))
	case "serviceUnavailableException", "internalServerException", "modelStreamErrorException", "modelTimeoutException":
		return model.NewProviderError(err)
	}
	return err
}

// The Bedrock middleware of the Anthropic SDK cannot send a count tokens request.
func (claudeModel) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, errors.New("Amazon Bedrock does not count tokens for Claude models")
}
