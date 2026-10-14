package eventhooks

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type hooksStateKey struct{}

type hooksState struct {
	hooks     []EventHook
	convo     conversation.Conversation
	requestID conversation.RequestID
}

func WithHooks(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, hooks ...EventHook) context.Context {
	hooksState := &hooksState{
		hooks:     hooks,
		convo:     convo,
		requestID: requestID,
	}
	return context.WithValue(ctx, hooksStateKey{}, hooksState)
}

func WithHooksFrom(ctx context.Context, otherCtx context.Context) context.Context {
	if hs, ok := getHooksState(otherCtx); ok {
		return WithHooks(ctx, hs.convo, hs.requestID, hs.hooks...)
	}
	return ctx
}

func OnRequestComplete(ctx context.Context, result serializable.Value) error {
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(RequestCompleteHook); ok {
				if err := hook.OnRequestComplete(ctx, hs.convo, hs.requestID, result); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// OnRequestFailed tells the hooks a request failed with err. It returns the
// first error a hook reports.
func OnRequestFailed(ctx context.Context, err error) error {
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(RequestFailedHook); ok {
				if err := hook.OnRequestFailed(ctx, hs.convo, hs.requestID, err); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func getHooksState(ctx context.Context) (*hooksState, bool) {
	hs := ctx.Value(hooksStateKey{})
	if hs != nil {
		return hs.(*hooksState), true
	}
	return nil, false
}

type EventHook interface {
}

type RequestCompleteHook interface {
	OnRequestComplete(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, result serializable.Value) error
}

type RequestFailedHook interface {
	OnRequestFailed(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, err error) error
}
