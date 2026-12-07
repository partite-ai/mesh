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

// responseWaitName is the wait of a call for the user's response to its task.
const responseWaitName = "task.response"

// ResumeToolRequest replies with the user's response to the task, or, when
// they cancelled it, with what the agent is told.
func (h ToolHandler) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return answeredTask{reply: &externaltool.CallResponse{Output: []any{resume.Response.Value}, IsError: resume.Response.IsError}}, nil
}

func (h ToolHandler) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	taskType := strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
	taskType, err := url.PathUnescape(taskType)
	if err != nil {
		return nil, err
	}

	def, ok := h.tasks[taskType]
	if !ok {
		return nil, errors.Enhanced(
			fmt.Errorf("unknown task type %q in tool URL %q", taskType, req.ToolURL),
		).WithUserMessage(fmt.Sprintf("unknown task type %q", taskType))
	}

	presentations, err := Presentations(def.UIForms, req.Input, def.OutputType)
	if inputErr, ok := errors.AsT[*UIFormInputError](err); ok {
		return nil, errors.Enhanced(
			fmt.Errorf("task type %q: %w", taskType, err),
		).WithUserMessage(fmt.Sprintf("the input does not fit the UI form of task type %q: %v", taskType, inputErr))
	}
	if err != nil {
		return nil, errors.Enhanced(
			fmt.Errorf("task type %q: %w", taskType, err),
		).WithUserMessage(fmt.Sprintf("task type %q has an invalid UI form", taskType))
	}

	data := conversation.TaskData{
		Kind:           conversation.TaskKindClientTask,
		ResponseSchema: serializable.JsonSchemaFromType(def.OutputType).AsVMap(),
		Details: serializable.NewMap(
			serializable.ObjectProperty{Key: "name", Value: serializable.VString(taskType)},
			serializable.ObjectProperty{Key: "input", Value: req.Input},
			serializable.ObjectProperty{Key: "presentations", Value: presentations},
		),
	}
	return &taskRequest{data: data.Value()}, nil
}

// answeredTask replies with the answer to the client task the call waited on.
type answeredTask struct {
	reply *externaltool.CallResponse
}

func (t answeredTask) Perform(context.Context) error {
	return nil
}

func (t answeredTask) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	return externaltool.ToolCallResultOf(t.reply), nil
}

// taskRequest is a task that waits for the user.
type taskRequest struct {
	data serializable.Value
}

func (t *taskRequest) Perform(context.Context) error {
	return nil
}

func (t *taskRequest) Commit(ctx context.Context, req conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	token, result := suspend(responseWaitName, nil)
	if err := req.AddTask(ctx, t.data, token); err != nil {
		return nil, err
	}
	return result, nil
}
