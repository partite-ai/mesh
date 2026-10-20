package mesh

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime/debug"

	errs "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

// Work is one piece of scheduled work: a step of a node, or a tool call. The
// worker that holds it calls Perform with no transaction open, then Commit in a
// write transaction. Perform keeps its outcome, an error included, for Commit;
// its error is returned only to be logged. Commit returns checkpoint.ErrNotDue
// when the work is no longer due, and the work is then done.
type Work interface {
	Perform(ctx context.Context) error
	Commit(ctx context.Context) error
}

// ResolveWork turns a token into the Work it refers to. It runs in a read-only
// transaction: it reads the state of the conversation, and loads the
// configuration the work needs. It returns checkpoint.ErrNotDue when the work is
// no longer due.
func (m *Mesh) ResolveWork(ctx context.Context, convo conversation.Conversation, token checkpoint.ResumeToken) (Work, error) {
	ctx = trace.ForConversation(ctx, convo)
	st, err := m.checkpointer.Load(ctx, convo, token.Checkpoint())
	if err != nil {
		return nil, err
	}
	ctx = eventhooks.WithHooks(ctx, convo, st.RequestID, m.eventHooks...)
	ctx = trace.SetCheckpoint(ctx, st.ID)

	active, err := convo.RequestActive(ctx, st.RequestID)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, checkpoint.ErrNotDue
	}

	n := &nodeContext{mesh: m, convo: convo, reqID: st.RequestID}
	var w Work
	err = catchPanic(ctx, func() error {
		if token.IsStep() {
			if !st.StepDue() {
				return checkpoint.ErrNotDue
			}
			node, err := m.node(st.NodeID)
			if err != nil {
				return err
			}
			w, err = node.resolveStep(ctx, n, st)
			return err
		}
		if !st.ToolCallDue(token.Action()) {
			return checkpoint.ErrNotDue
		}
		w, err = m.resolveToolCall(ctx, n, st, token.Action())
		return err
	})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// commit runs fn in an update of the request the work belongs to. A request
// that has ended makes the work not due.
func (m *Mesh) commit(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, cp checkpoint.ID, fn func(ctx context.Context, n *nodeContext) error) error {
	ctx = trace.ForConversation(ctx, convo)
	ctx = eventhooks.WithHooks(ctx, convo, requestID, m.eventHooks...)
	ctx = trace.SetCheckpoint(ctx, cp)
	err := catchPanic(ctx, func() error {
		return convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
			return fn(ctx, &nodeContext{mesh: m, convo: convo, reqID: req.ID(), req: req})
		})
	})
	if errors.Is(err, conversation.ErrRequestNotActive) {
		return checkpoint.ErrNotDue
	}
	return err
}

// failRequest ends a request with an error.
func failRequest(ctx context.Context, n *nodeContext, cause error) error {
	if hookErr := eventhooks.OnRequestFailed(ctx, cause); hookErr != nil {
		log.Error(ctx, "request failed hook returned an error", "error", hookErr)
	}
	return n.req.AddError(ctx, serializable.VString(cause.Error()))
}

type toolCallWork struct {
	mesh       *Mesh
	convo      conversation.Conversation
	requestID  conversation.RequestID
	checkpoint checkpoint.ID
	actionID   string
	request    externaltool.ToolRequest
	failure    error
}

func (m *Mesh) resolveToolCall(ctx context.Context, n *nodeContext, st *checkpoint.State, actionID string) (Work, error) {
	action, _ := st.Action(actionID)
	w := &toolCallWork{
		mesh:       m,
		convo:      n.convo,
		requestID:  st.RequestID,
		checkpoint: st.ID,
		actionID:   actionID,
	}

	toolURL, err := actionToolURL(action)
	if err != nil {
		return nil, err
	}
	var request externaltool.ToolRequest
	if resumption, ok := st.Resumptions[actionID]; ok {
		// The call suspended, and the response it waited for came.
		request, err = m.toolExecutor.ResumeToolRequest(ctx, &externaltool.ResumeRequest{
			Conversation: n.convo,
			RequestID:    st.RequestID,
			ToolURL:      toolURL,
			WaitName:     resumption.WaitName,
			State:        resumption.State,
			Response:     resumption.Response,
		})
	} else {
		input, _ := action.Input.(serializable.VMap)
		request, err = m.toolExecutor.PrepareToolRequest(ctx, &externaltool.CallRequest{
			Conversation: n.convo,
			RequestID:    st.RequestID,
			ToolURL:      toolURL,
			Input:        input,
		})
	}
	if err != nil {
		// A call that cannot be prepared failed, and the agent sees why.
		w.failure = err
		return w, nil
	}
	w.request = request
	return w, nil
}

func actionToolURL(action *checkpoint.Action) (*url.URL, error) {
	raw, ok := serializable.GetMapValue[string](action.Target, "url")
	if !ok {
		return nil, fmt.Errorf("tool call %s has no URL", action.ActionID)
	}
	return url.Parse(raw)
}

func (w *toolCallWork) Perform(ctx context.Context) error {
	if w.request == nil {
		return w.failure
	}
	ctx = trace.ForConversation(ctx, w.convo)
	w.failure = catchPanic(ctx, func() error {
		return w.request.Perform(ctx)
	})
	return w.failure
}

func (w *toolCallWork) Commit(ctx context.Context) error {
	return w.mesh.commit(ctx, w.convo, w.requestID, w.checkpoint, func(ctx context.Context, n *nodeContext) error {
		st, err := w.mesh.checkpointer.Load(ctx, w.convo, w.checkpoint)
		if err != nil {
			return err
		}
		if !st.ToolCallDue(w.actionID) {
			return checkpoint.ErrNotDue
		}

		var response *externaltool.CallResponse
		if w.failure != nil {
			response = toolErrorResponse(ctx, w.failure)
		} else {
			suspend, suspended := externaltool.NewSuspend(checkpoint.ToolCallToken(w.checkpoint, w.actionID).Value())
			result, err := w.request.Commit(ctx, n.req, suspend)
			if err != nil {
				return err
			}
			if result.IsSuspended() {
				waitName, state := result.Suspension()
				return w.mesh.checkpointer.AddSuspension(ctx, w.convo, w.checkpoint, w.actionID, waitName, state)
			}
			if suspended() {
				return fmt.Errorf("tool call %s suspended but returned a reply", w.actionID)
			}
			reply, ok := result.Reply()
			if !ok || reply == nil {
				return fmt.Errorf("tool call %s returned no result", w.actionID)
			}
			response = reply
		}

		values, err := toolResponseToValues(ctx, w.convo, response)
		if err != nil {
			return fmt.Errorf("failed to convert tool response to values: %w", err)
		}
		return w.mesh.join(ctx, n, w.checkpoint, &checkpoint.Result{
			ActionID: w.actionID,
			Results:  values,
			IsError:  response.IsError,
		})
	})
}

// toolErrorResponse is what the agent sees of a tool that failed. An error that
// carries a message for the user shows it; any other error is opaque, because it
// may hold internal detail.
func toolErrorResponse(ctx context.Context, err error) *externaltool.CallResponse {
	if errWithMsg, ok := errs.AsT[errs.ErrorWithMessage](err); ok {
		return &externaltool.CallResponse{
			Output:  []any{serializable.VString(errWithMsg.ErrorMessage())},
			IsError: true,
		}
	}
	return &externaltool.CallResponse{
		Output:  []any{serializable.VString(errs.CreateOpaqueErrorMessage(ctx, err, "Internal error calling tool"))},
		IsError: true,
	}
}

// failedStep is a step that cannot be taken: Commit ends the request with its
// error.
type failedStep struct {
	mesh       *Mesh
	convo      conversation.Conversation
	requestID  conversation.RequestID
	checkpoint checkpoint.ID
	cause      error
}

func (w *failedStep) Perform(context.Context) error {
	return nil
}

func (w *failedStep) Commit(ctx context.Context) error {
	return w.mesh.commit(ctx, w.convo, w.requestID, w.checkpoint, func(ctx context.Context, n *nodeContext) error {
		st, err := w.mesh.checkpointer.Load(ctx, w.convo, w.checkpoint)
		if err != nil {
			return err
		}
		if !st.StepDue() {
			return checkpoint.ErrNotDue
		}
		return failRequest(ctx, n, w.cause)
	})
}

func catchPanic(ctx context.Context, f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			// The returned error reaches the request, and from there the caller,
			// so the stack goes to the log instead of into the message.
			log.Error(ctx, "recovered from panic executing action", "panic", r, "stack", string(debug.Stack()))
			if re, ok := r.(error); ok {
				err = re
			} else {
				err = fmt.Errorf("recovered from panic: %v", r)
			}
		}
	}()
	err = f()
	return
}
