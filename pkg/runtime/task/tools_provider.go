package task

import (
	"context"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// ConfiguredToolsProvider exposes a fixed list of author-defined tasks to an
// agent as `task://<name>` tools. Each task surfaces with its input message
// type so the LLM gets the correct argument schema. The output type travels
// separately and is embedded by ToolHandler when the tool is invoked.
type ConfiguredToolsProvider struct {
	tasks []TaskDefinition
}

func NewConfiguredToolsProvider(tasks []TaskDefinition) ConfiguredToolsProvider {
	return ConfiguredToolsProvider{tasks: tasks}
}

func (p ConfiguredToolsProvider) GetAgentToolDefinitions(ctx context.Context, _ conversation.Conversation, _ conversation.Request) ([]*externaltool.Definition, error) {
	defs := make([]*externaltool.Definition, 0, len(p.tasks))
	for _, t := range p.tasks {
		defs = append(defs, &externaltool.Definition{
			URL: &url.URL{
				Scheme:  "task",
				Path:    "/" + t.Name,
				RawPath: "/" + url.PathEscape(t.Name),
			},
			Name:        t.Name,
			Description: t.Description,
			MessageType: t.InputMessageType,
			Enabled:     binding.Const(true),
		})
	}
	return defs, nil
}

// GetAgentContextParts contributes nothing to an agent's prompt. This
// provider contributes tools alone.
func (ConfiguredToolsProvider) GetAgentContextParts(context.Context, conversation.Conversation, conversation.Request, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}
