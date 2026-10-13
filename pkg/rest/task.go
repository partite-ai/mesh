package rest

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// taskCancelledResponse is the data of the task response that cancels a task.
// A task's output is always an object, so a string cannot be mistaken for one.
const taskCancelledResponse = serializable.VString("cancelled")

// taskCancelledMessage is what the agent's tool call returns when the user
// cancels the task it started.
const taskCancelledMessage = "The user cancelled this task."

// openTask returns a task of a request that has no response yet. The error is
// a not-found or conflict error when the task is not open.
func openTask(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, taskID conversation.RequestOutputID) (conversation.RequestOutput, error) {
	task, err := convo.GetRequestOutput(ctx, requestID, taskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return task, errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("task not found")
		}
		return task, err
	}
	if task.OutputType != conversation.RequestOutputTypeTask {
		return task, errors.Enhanced(fmt.Errorf("output %s is a %s", taskID.ExternalRepresentation(), task.OutputType)).
			WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("task not found")
	}
	for output, err := range convo.GetRequestOutputs(ctx, requestID, conversation.GetRequestOutputsOptionNonBlocking{}) {
		if err != nil {
			return task, err
		}
		answered := output.OutputType == conversation.RequestOutputTypeTaskResponse &&
			output.InReplyTo.HasValue() && output.InReplyTo.Value() == common.EntityID[conversation.RequestOutput](taskID)
		ended := output.OutputType == conversation.RequestOutputTypeResponse ||
			output.OutputType == conversation.RequestOutputTypeError ||
			output.OutputType == conversation.RequestOutputTypeCancelled
		if answered || ended {
			return task, errors.Enhanced(fmt.Errorf("task %s is not open", taskID.ExternalRepresentation())).
				WithCategory(errors.ErrorCategoryConflict).WithUserMessage("task is not open")
		}
	}
	return task, nil
}

// completeTask completes an open task with an output, and resumes the request.
// The output must match the output schema stored on the task; a mismatch is a
// validation error.
func completeTask(ctx context.Context, m *mesh.Mesh, convo conversation.Conversation, requestID conversation.RequestID, task conversation.RequestOutput, output serializable.Value) error {
	outputType, err := taskOutputType(task)
	if err != nil {
		return err
	}
	validated, err := outputType.Validate(output)
	if err != nil {
		return errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage(err.Error())
	}
	token, err := checkpoint.ResumeTokenFrom(task.ResumeToken)
	if err != nil {
		return err
	}
	err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
		return req.AddTaskResponse(ctx, validated, task.ID)
	})
	if err != nil {
		return err
	}
	return m.Resume(ctx, convo, token, &externaltool.CallResponse{Output: []any{validated}})
}

// cancelTask cancels an open task, and resumes the request. The agent's tool
// call that started the task returns an error, and the request goes on.
func cancelTask(ctx context.Context, m *mesh.Mesh, convo conversation.Conversation, requestID conversation.RequestID, task conversation.RequestOutput) error {
	token, err := checkpoint.ResumeTokenFrom(task.ResumeToken)
	if err != nil {
		return err
	}
	err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
		return req.AddTaskResponse(ctx, taskCancelledResponse, task.ID)
	})
	if err != nil {
		return err
	}
	return m.Resume(ctx, convo, token, &externaltool.CallResponse{
		Output:  []any{serializable.VString(taskCancelledMessage)},
		IsError: true,
	})
}

// taskOutputType reads the output type stored on a task.
func taskOutputType(task conversation.RequestOutput) (serializable.Type, error) {
	dataMap, ok := task.Data.(serializable.VMap)
	if !ok {
		return nil, errors.New("task data is not a map")
	}
	schemaValue, ok := dataMap.Get("output_schema")
	if !ok || schemaValue == nil {
		return nil, errors.New("task has no output schema")
	}
	var buf bytes.Buffer
	if err := serializable.WriteJSON(&buf, schemaValue); err != nil {
		return nil, err
	}
	return serializable.TypeFromJsonSchema(&buf)
}
