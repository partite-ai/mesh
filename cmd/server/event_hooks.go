package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type LimitEventHooks struct {
	maxIterations          int
	maxToolFailuresPerTool int
	maxToolFailures        int
}

func (h *LimitEventHooks) OnModelError(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, err error) error {
	var merr model.ModelError
	if !errors.As(err, &merr) {
		return err
	}

	if merr.IsTransient() {
		var rerr model.RetryableModelError
		if errors.As(err, &rerr) {
			delay := time.Until(rerr.RetryAt())
			if delay > 0 {
				time.Sleep(delay)
			}
		} else {
			// FUTURE: make this adjustable or implement exponential backoff
			time.Sleep(1 * time.Second)
		}
		return nil
	}

	return err
}

func (h *LimitEventHooks) OnModelIteration(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) error {
	return convo.UpdateRequestAttachment(ctx, requestID, "limit_event_hooks:model_iterations", func(ctx context.Context, data serializable.Value) (serializable.Value, error) {
		if data == nil {
			data = serializable.VFloat(0)
		}

		if vi, ok := data.(serializable.VFloat); ok {
			vi++
			if vi > serializable.VFloat(h.maxIterations) {
				return nil, fmt.Errorf("max iterations exceeded")
			}
			return vi, nil
		} else {
			return nil, errors.New("invalid attachment data for limit_event_hooks:model_iterations")
		}
	})
}
