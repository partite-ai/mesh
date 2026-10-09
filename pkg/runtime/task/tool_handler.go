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
// outputs that the user is expected to complete. The output schema and the
// presentations of each known task are denormalized onto the task
// record so the conversation stays self-contained: in-flight tasks are immune
// to later config edits/deletes, clients receive the schema and the UI forms in
// the task event, and the completion handler validates the submitted body
// without a config lookup.
type ToolHandler struct {
	tasks map[string]TaskDefinition
}

// NewToolHandler constructs a ToolHandler from the union of tasks reachable
// in the mesh version.
func NewToolHandler(tasks []TaskDefinition) ToolHandler {
	byName := make(map[string]TaskDefinition, len(tasks))
	for _, t := range tasks {
		byName[t.Name] = t
	}
	return ToolHandler{tasks: byName}
}

func (h ToolHandler) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	taskType := strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
	taskType, err := url.PathUnescape(taskType)
	if err != nil {
		return err
	}

	def, ok := h.tasks[taskType]
	if !ok {
		return errors.Enhanced(
			fmt.Errorf("unknown task type %q in tool URL %q", taskType, req.ToolURL),
		).WithUserMessage(fmt.Sprintf("unknown task type %q", taskType))
	}

	presentations, err := Presentations(def.UIForms, req.Input)
	if inputErr, ok := errors.AsT[*UIFormInputError](err); ok {
		return errors.Enhanced(
			fmt.Errorf("task type %q: %w", taskType, err),
		).WithUserMessage(fmt.Sprintf("the input does not fit the UI form of task type %q: %v", taskType, inputErr))
	}
	if err != nil {
		return errors.Enhanced(
			fmt.Errorf("task type %q: %w", taskType, err),
		).WithUserMessage(fmt.Sprintf("task type %q has an invalid UI form", taskType))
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
			Value: serializable.JsonSchemaFromType(def.OutputType).AsVMap(),
		},
		serializable.ObjectProperty{
			Key:   "presentations",
			Value: presentations,
		},
	)

	resumeToken := req.Replier.GetResumeToken()
	return req.Conversation.UpdateRequest(ctx, req.RequestID, func(ctx context.Context, req conversation.Request) error {
		return req.AddTask(ctx, data, resumeToken)
	})
}
