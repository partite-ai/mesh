package rest

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// taskCancelledResponse is the data of the task response that cancels a task.
// A task's output is always an object, so a string cannot be mistaken for one.
const taskCancelledResponse = serializable.VString("cancelled")

// taskCancelledResume is what the call that started a task is resumed with
// when the task is cancelled. Whatever started the task decides what that
// means: a client task tells the agent so, and an approval declines the call.
var taskCancelledResume = externaltool.ResumeResponse{Value: serializable.VString("The user cancelled this task."), IsError: true}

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

// completeTask completes an open task with an output, and resumes the call
// that waits on it with the output. The output must match the task's response schema; a
// mismatch is a validation error.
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
	return m.Resume(ctx, convo, token, externaltool.ResumeResponse{Value: validated})
}

// cancelTask cancels an open task, and resumes the call that waits on it with
// the cancellation.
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
	return m.Resume(ctx, convo, token, taskCancelledResume)
}

// taskOutputType reads the output type stored on a task.
func taskOutputType(task conversation.RequestOutput) (serializable.Type, error) {
	schema := conversation.ReadTaskData(task.Data).ResponseSchema
	if schema == nil {
		return nil, errors.New("task has no response schema")
	}
	var buf bytes.Buffer
	if err := serializable.WriteRawJSON(&buf, schema); err != nil {
		return nil, err
	}
	return serializable.TypeFromJsonSchema(&buf)
}
