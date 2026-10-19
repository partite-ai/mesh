package task

import (
	"context"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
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

// PrepareAllowedContext gives the tasks allowed reports true for, as tools.
func (p ConfiguredToolsProvider) PrepareAllowedContext(_ context.Context, _ conversation.Conversation, _ conversation.RequestID, allowed func(boundary.Injection) bool) (agentcontext.Context, error) {
	defs := make([]*externaltool.Definition, 0, len(p.tasks))
	for _, t := range p.tasks {
		if !allowed(boundary.Task{Name: t.Name}.Injection()) {
			continue
		}
		defs = append(defs, &externaltool.Definition{
			URL: &url.URL{
				Scheme:  "task",
				Path:    "/" + t.Name,
				RawPath: "/" + url.PathEscape(t.Name),
			},
			Name:        t.Name,
			Description: t.Description,
			MessageType: t.InputMessageType,
		})
	}
	return agentcontext.Static{Tools: defs}, nil
}

// DescribeTool says what task a task:// URL starts, as boundary rules see it.
func DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	return boundary.Task{Name: strings.TrimPrefix(toolURL.Path, "/")}.Tool(), nil
}
