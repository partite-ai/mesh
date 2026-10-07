package mesh

import (
	"context"
	"fmt"
	"net/url"
	"runtime/debug"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type ActionExecutor struct {
	dispatcher         ActionDispatcher
	toolRequestHandler ToolRequestHandler
	links              map[LinkID]*link
	nodes              map[NodeID]Node
}

func (e *ActionExecutor) ExecuteTraverseLinkAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, linkID LinkID, message serializable.VMap) error {
	ctx = trace.ForConversation(ctx, convo)
	return catchPanic(ctx, func() error {
		return e.doExecuteTraverseLinkAction(ctx, convo, requestID, checkpointID, actionID, linkID, message)
	})
}

func (e *ActionExecutor) doExecuteTraverseLinkAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, linkID LinkID, message serializable.VMap) error {
	return convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
		actionLink, ok := e.links[linkID]
		if !ok {
			return fmt.Errorf("link not found: %s", linkID)
		}

		// If the link doesn't transfer control, then the link defines the acceptable responses
		var responseLinks []*checkpoint.ResponseLink
		if actionLink.transfersControl {
			cp, err := convo.GetCheckpoint(ctx, checkpointID)
			if err != nil {
				return fmt.Errorf("failed to get checkpoint: %w", err)
			}
			responseLinks = cp.ResponseLinks()
		} else {
			responseLinks = make([]*checkpoint.ResponseLink, 0, len(actionLink.responses))
			for _, response := range actionLink.responses {
				responseLinks = append(responseLinks, &checkpoint.ResponseLink{
					LinkID:                string(actionLink.id),
					ResponseName:          response.Name,
					CompletedCheckpointID: checkpointID,
					CompletedActionID:     actionID,
				})
			}
		}

		if actionLink.messageType != nil {
			vv, err := actionLink.messageType.Validate(message)
			if err != nil {
				return fmt.Errorf("invalid message: %w", err)
			}
			message = vv.(serializable.VMap)
		}

		ctx = trace.AddHop(ctx, checkpointID, requestID, string(linkID), actionID)

		state, actions, err := actionLink.node.enter(ctx, convo, req, responseLinks, message)
		if err != nil {
			return fmt.Errorf("failed to enter state: %w", err)
		}

		return e.handleNodeActions(ctx, convo, req, actionLink.node, state, responseLinks, actions)
	})
}

func (e *ActionExecutor) ExecuteCallToolAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, toolURL *url.URL, message serializable.VMap) error {
	ctx = trace.ForConversation(ctx, convo)
	return catchPanic(ctx, func() error {
		return e.doExecuteCallToolAction(ctx, convo, requestID, checkpointID, actionID, toolURL, message)
	})
}

func (e *ActionExecutor) doExecuteCallToolAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, toolURL *url.URL, message serializable.VMap) error {
	replier := &toolReplier{
		requestID:    requestID,
		checkpointID: checkpointID,
		actionID:     actionID,
	}

	err := e.toolRequestHandler.HandleToolRequest(ctx, &externaltool.CallRequest{
		Conversation: convo,
		RequestID:    requestID,
		ToolURL:      toolURL,
		Input:        message,
		Replier:      replier,
	})

	if err != nil {
		// If the tool call failed, we always want to expose the failure to the LLM so it can decide
		// what to do with it. If the error is has been wrapped in a user message, we can provide that
		// to the LLM, otherwise, for security we want to wrap it into an opaque "Internal error" message.
		if errWithMsg, ok := errors.AsT[errors.ErrorWithMessage](err); ok {
			replier.Reply(&externaltool.CallResponse{
				Output: []any{
					serializable.VString(errWithMsg.ErrorMessage()),
				},
				IsError: true,
			})
		} else {
			msg := errors.CreateOpaqueErrorMessage(ctx, err, "Internal error calling tool")
			replier.Reply(&externaltool.CallResponse{
				Output: []any{
					serializable.VString(msg),
				},
				IsError: true,
			})
		}
	}

	if replier.shouldContinue {
		responseValues, err := toolResponseToValues(ctx, convo, replier.response)
		if err != nil {
			return fmt.Errorf("failed to convert tool response to values: %w", err)
		}
		return e.dispatcher.DispatchCompleteAction(ctx, convo, requestID, checkpointID, actionID, responseValues, replier.response.IsError)
	}

	return nil
}

func (e *ActionExecutor) ExecuteCompleteAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, results []serializable.Value, isError bool) error {
	ctx = trace.ForConversation(ctx, convo)
	return catchPanic(ctx, func() error {
		return e.doExecuteCompleteAction(ctx, convo, requestID, checkpointID, actionID, results, isError)
	})
}

func (e *ActionExecutor) doExecuteCompleteAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, results []serializable.Value, isError bool) error {
	return convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
		checkpoint, err := convo.GetCheckpoint(ctx, checkpointID)
		if err != nil {
			return fmt.Errorf("failed to get checkpoint: %w", err)
		}
		allComplete, err := checkpoint.CompleteAction(ctx, actionID, results, isError)
		if err != nil {
			return fmt.Errorf("failed to complete action: %w", err)
		}

		if allComplete {
			node, ok := e.nodes[NodeID(checkpoint.NodeID())]
			if !ok {
				return fmt.Errorf("node not found: %s", checkpoint.NodeID())
			}

			results := make([]nodeActionResult, 0, len(results))
			actionResults, err := checkpoint.GetActionResults(ctx)
			if err != nil {
				return fmt.Errorf("failed to get action results: %w", err)
			}
			for actionResult := range actionResults {
				results = append(results, nodeActionResult{
					id:      actionResult.ActionID(),
					results: actionResult.Results(),
					isError: actionResult.IsError(),
				})
			}

			ctx = trace.SetCheckpoint(ctx, checkpointID)
			state, actions, err := node.resume(ctx, convo, req, checkpoint.ResponseLinks(), checkpoint.NodeState(), results)

			if err != nil {
				return fmt.Errorf("failed to resume state: %w", err)
			}

			if len(actions) == 0 {
				return nil
			}

			return e.handleNodeActions(ctx, convo, req, node, state, checkpoint.ResponseLinks(), actions)
		}

		return nil
	})
}

func (e *ActionExecutor) handleNodeActions(ctx context.Context, convo conversation.Conversation, request conversation.Request, node Node, state serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []nodeAction) error {
retryUntilPendingActions:
	for {
		var pendingActions []nodeAction
		var actionResults []nodeActionResult
		var checkpointActions []*checkpoint.Action
		for _, action := range actions {
			if action.isFinal() && len(actions) != 1 {
				results := []serializable.Value{serializable.VString("this tool cannot be used in parallel with other tools")}
				checkpointActions = append(checkpointActions, &checkpoint.Action{
					ActionID:   action.actionID(),
					ActionType: action.actionType(),
					Target:     action.target(),
					Input:      action.input(),
					Status:     checkpoint.ActionStatusComplete,
					Results:    results,
					IsError:    true,
				})
				actionResults = append(actionResults, nodeActionResult{
					id:      action.actionID(),
					isError: true,
					results: results,
				})
				continue
			}

			status := checkpoint.ActionStatusPending
			if action.isFinal() {
				status = checkpoint.ActionStatusComplete
			}
			checkpointActions = append(checkpointActions, &checkpoint.Action{
				ActionID:   action.actionID(),
				ActionType: action.actionType(),
				Target:     action.target(),
				Input:      action.input(),
				Status:     status,
			})
			pendingActions = append(pendingActions, action)
		}

		cp, err := convo.CreateCheckpoint(ctx, string(node.nodeID()), state, responseLinks, checkpointActions)
		trace.AddCheckpoint(ctx, cp.ID())

		if err != nil {
			return fmt.Errorf("failed to create checkpoint: %w", err)
		}

		if len(pendingActions) == 0 {
			state, actions, err = node.resume(ctx, convo, request, responseLinks, state, actionResults)
			if err != nil {
				return fmt.Errorf("failed to enter state: %w", err)
			}
			continue retryUntilPendingActions
		}

		for _, action := range pendingActions {
			if err := action.dispatch(ctx, convo, request.ID(), cp.ID(), e.dispatcher); err != nil {
				return fmt.Errorf("failed to dispatch action: %w", err)
			}
		}

		return nil
	}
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
