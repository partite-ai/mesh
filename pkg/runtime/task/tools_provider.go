package task

import (
	"context"
	"fmt"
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
func (p ConfiguredToolsProvider) PrepareAllowedContext(_ context.Context, _ conversation.Conversation, _ conversation.RequestID, allowed func(boundary.Provided) bool) (agentcontext.Context, error) {
	defs := make([]*externaltool.Definition, 0, len(p.tasks))
	for _, t := range p.tasks {
		if !allowed(boundary.ClientTaskTool(t.Name)) {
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

// ToolDescriber says what task a task:// URL starts, as boundary rules see
// it, and what input it takes. definitions are the tasks a mesh's agents
// have, by name; the mesh fills it in as it is built.
func ToolDescriber(definitions map[string]TaskDefinition) boundary.ToolDescriber {
	return toolDescriber{definitions: definitions}
}

type toolDescriber struct {
	definitions map[string]TaskDefinition
}

func (toolDescriber) DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	return boundary.ClientTaskTool(strings.TrimPrefix(toolURL.Path, "/")), nil
}

func (d toolDescriber) PrepareToolInput(_ context.Context, _ conversation.Conversation, toolURL *url.URL) (boundary.ToolInputFetch, error) {
	name := strings.TrimPrefix(toolURL.Path, "/")
	definition, ok := d.definitions[name]
	if !ok {
		return nil, fmt.Errorf("no task %q", name)
	}
	return boundary.FixedToolInput(definition.InputMessageType), nil
}
