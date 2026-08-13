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

func OnModelError(ctx context.Context, err error) error {
	suppressError := false
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(ModelErrorHook); ok {
				suppressError = true
				if err := hook.OnModelError(ctx, hs.convo, hs.requestID, err); err != nil {
					return err
				}
			}
		}
	}
	if suppressError {
		return nil
	}
	return err
}

func OnUnknownTool(ctx context.Context, name string) error {
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(UnknownToolHook); ok {
				if err := hook.OnUnknownTool(ctx, hs.convo, hs.requestID, name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func OnModelIteration(ctx context.Context) error {
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(ModelIterationHook); ok {
				if err := hook.OnModelIteration(ctx, hs.convo, hs.requestID); err != nil {
					return err
				}
			}
		}
	}
	return nil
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

func OnRequestFailed(ctx context.Context, err error) error {
	suppressError := false
	if hs, ok := getHooksState(ctx); ok {
		for _, hook := range hs.hooks {
			if hook, ok := hook.(RequestFailedHook); ok {
				suppressError = true
				if err := hook.OnRequestFailed(ctx, hs.convo, hs.requestID, err); err != nil {
					return err
				}
			}
		}
	}
	if suppressError {
		return nil
	}
	return err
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

type ModelErrorHook interface {
	OnModelError(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, err error) error
}

type UnknownToolHook interface {
	OnUnknownTool(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, name string) error
}

type ModelIterationHook interface {
	OnModelIteration(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) error
}

type RequestCompleteHook interface {
	OnRequestComplete(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, result serializable.Value) error
}

type RequestFailedHook interface {
	OnRequestFailed(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, err error) error
}
