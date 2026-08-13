package mesh

import (
	"context"
	"net/url"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ActionDispatcherProvider func(executor *ActionExecutor) ActionDispatcher

type ActionDispatcher interface {
	DispatchTraverseLinkAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, linkID LinkID, message serializable.VMap) error
	DispatchCallToolAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, toolURL *url.URL, message serializable.VMap) error
	DispatchCompleteAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, results []serializable.Value, isError bool) error
}

type SimpleDispatcherOperationWrapper func(ctx context.Context, fn func(ctx context.Context) error)
type SimpleDispatcher struct {
	wrapper  SimpleDispatcherOperationWrapper
	executor *ActionExecutor
}

func SimpleDispatcherProvider(
	wrapper SimpleDispatcherOperationWrapper,
) func(executor *ActionExecutor) ActionDispatcher {
	if wrapper == nil {
		wrapper = func(ctx context.Context, fn func(ctx context.Context) error) {
			fn(ctx)
		}
	}
	return func(executor *ActionExecutor) ActionDispatcher {
		return &SimpleDispatcher{
			executor: executor,
			wrapper:  wrapper,
		}
	}
}

func (d *SimpleDispatcher) DispatchTraverseLinkAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, linkID LinkID, message serializable.VMap) error {
	go func() {
		d.wrapper(ctx, func(ctx context.Context) error {
			err := d.executor.ExecuteTraverseLinkAction(ctx, convo, requestID, checkpointID, actionID, linkID, message)
			if err != nil {
				log.Error(ctx, "failed to execute traverse link action", "error", err, "checkpointID", checkpointID, "actionID", actionID, "linkID", linkID)
				eventhooks.OnRequestFailed(ctx, err)
				err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
					return req.AddError(ctx, serializable.VString(err.Error()))
				})
			}
			return err
		})
	}()
	return nil
}

func (d *SimpleDispatcher) DispatchCallToolAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, toolURL *url.URL, message serializable.VMap) error {
	go func() {
		d.wrapper(ctx, func(ctx context.Context) error {
			err := d.executor.ExecuteCallToolAction(ctx, convo, requestID, checkpointID, actionID, toolURL, message)
			if err != nil {
				log.Error(ctx, "failed to execute call tool action", "error", err, "checkpointID", checkpointID, "actionID", actionID, "toolURL", toolURL)
				eventhooks.OnRequestFailed(ctx, err)
				err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
					return req.AddError(ctx, serializable.VString(err.Error()))
				})
			}

			return err
		})
	}()
	return nil
}

func (d *SimpleDispatcher) DispatchCompleteAction(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, actionID string, results []serializable.Value, isError bool) error {
	go func() {
		d.wrapper(ctx, func(ctx context.Context) error {
			err := d.executor.ExecuteCompleteAction(ctx, convo, requestID, checkpointID, actionID, results, isError)
			if err != nil {
				log.Error(ctx, "failed to execute complete action", "error", err, "checkpointID", checkpointID, "actionID", actionID, "results", results, "isError", isError)
				eventhooks.OnRequestFailed(ctx, err)
				err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
					return req.AddError(ctx, serializable.VString(err.Error()))
				})
			}
			return err
		})
	}()
	return nil
}
