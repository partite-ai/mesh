package task

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// ToolHandler routes `task://<name>` tool calls to the conversation as task
// outputs that the user is expected to complete. The output schema of each
// known task is denormalized onto the task record so the conversation stays
// self-contained: in-flight tasks are immune to later config edits/deletes,
// clients receive the schema in the task event, and the completion handler
// validates the submitted body without a config lookup.
type ToolHandler struct {
	outputTypes map[string]serializable.Type
}

// NewToolHandler constructs a ToolHandler with a name→output-type map built
// from the union of tasks reachable in the mesh version.
func NewToolHandler(tasks []TaskDefinition) ToolHandler {
	outputTypes := make(map[string]serializable.Type, len(tasks))
	for _, t := range tasks {
		outputTypes[t.Name] = t.OutputType
	}
	return ToolHandler{outputTypes: outputTypes}
}

func (h ToolHandler) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	taskType := strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
	taskType, err := url.PathUnescape(taskType)
	if err != nil {
		return err
	}

	outputType, ok := h.outputTypes[taskType]
	if !ok {
		return errors.Enhanced(
			fmt.Errorf("unknown task type %q in tool URL %q", taskType, req.ToolURL),
		).WithUserMessage(fmt.Sprintf("unknown task type %q", taskType))
	}

	data := serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "input",
			Value: req.Input,
		},
		serializable.ObjectProperty{
			Key:   "task_type",
			Value: serializable.VString(taskType),
		},
		serializable.ObjectProperty{
			Key:   "output_schema",
			Value: serializable.JsonSchemaFromType(outputType).AsVMap(),
		},
	)

	resumeToken := req.Replier.GetResumeToken()
	return req.Conversation.UpdateRequest(ctx, req.RequestID, func(ctx context.Context, req conversation.Request) error {
		return req.AddTask(ctx, data, resumeToken)
	})
}
