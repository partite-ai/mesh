package runtime_test

import (
	"context"
	stderrors "errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// endHook keeps the ends of requests it heard of, and fails with fail.
type endHook struct {
	heard []string
	fail  error
}

func (h *endHook) OnRequestComplete(_ context.Context, _ conversation.Conversation, requestID conversation.RequestID, _ serializable.Value) error {
	h.heard = append(h.heard, "complete "+string(requestID))
	return h.fail
}

func (h *endHook) OnRequestFailed(_ context.Context, _ conversation.Conversation, requestID conversation.RequestID, _ serializable.Value) error {
	h.heard = append(h.heard, "failed "+string(requestID))
	return h.fail
}

func (h *endHook) OnRequestCancelled(_ context.Context, _ conversation.Conversation, requestID conversation.RequestID) error {
	h.heard = append(h.heard, "cancelled "+string(requestID))
	return h.fail
}

// startRequest commits a conversation with one active request.
func startRequest(t *testing.T, cs *runtime.ConversationStore, txDB *tx.DB) (*runtime.Conversation, conversation.RequestID) {
	t.Helper()
	ctx := t.Context()
	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "cmsh_one", "cmsv_one")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	requestID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestID, error) {
		return conv.AddRequest(ctx, "ask", jsonValue(t, `{"q":"hi"}`))
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}
	return conv, requestID
}

func updateRequest(t *testing.T, txDB *tx.DB, conv *runtime.Conversation, requestID conversation.RequestID, updater conversation.RequestUpdater) error {
	t.Helper()
	_, err := tx.DoTx(t.Context(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.UpdateRequest(ctx, requestID, updater)
	})
	return err
}

func cancel(t *testing.T, txDB *tx.DB, conv *runtime.Conversation, requestID conversation.RequestID) error {
	t.Helper()
	_, err := tx.DoTx(t.Context(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.CancelRequest(ctx, requestID)
	})
	return err
}

func requestActive(t *testing.T, txDB *tx.DB, conv *runtime.Conversation, requestID conversation.RequestID) bool {
	t.Helper()
	active, err := tx.DoTx(t.Context(), txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (bool, error) {
		return conv.RequestActive(ctx, requestID)
	})
	if err != nil {
		t.Fatalf("request active: %v", err)
	}
	return active
}

// Each way a request ends is heard once by the hooks: a response, an error,
// and a cancel.
func TestHooksHearEachEndOfARequest(t *testing.T) {
	hook := &endHook{}
	cs, txDB := setupStore(t, runtime.WithEventHooks(hook))

	conv, completed := startRequest(t, cs, txDB)
	if err := updateRequest(t, txDB, conv, completed, func(ctx context.Context, req conversation.Request) error {
		if err := req.AddMessage(ctx, jsonValue(t, `"working"`)); err != nil {
			return err
		}
		return req.AddResponse(ctx, jsonValue(t, `"done"`))
	}); err != nil {
		t.Fatalf("respond: %v", err)
	}

	failedOn, failed := startRequest(t, cs, txDB)
	if err := updateRequest(t, txDB, failedOn, failed, func(ctx context.Context, req conversation.Request) error {
		return req.AddError(ctx, serializable.VString("it broke"))
	}); err != nil {
		t.Fatalf("fail: %v", err)
	}

	cancelledOn, cancelled := startRequest(t, cs, txDB)
	if err := cancel(t, txDB, cancelledOn, cancelled); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := cancel(t, txDB, cancelledOn, cancelled); !stderrors.Is(err, conversation.ErrRequestNotActive) {
		t.Fatalf("second cancel = %v, want ErrRequestNotActive", err)
	}

	want := []string{"complete " + string(completed), "failed " + string(failed), "cancelled " + string(cancelled)}
	if len(hook.heard) != len(want) {
		t.Fatalf("heard %v, want %v", hook.heard, want)
	}
	for i := range want {
		if hook.heard[i] != want[i] {
			t.Fatalf("heard %v, want %v", hook.heard, want)
		}
	}
}

// A hook that fails a completion or a cancel stops it: the request stays
// active. A hook that fails on a failure doesn't: the request has failed.
func TestAFailingHookStopsACompletionOrACancelButNotAFailure(t *testing.T) {
	hook := &endHook{fail: stderrors.New("the hook broke")}
	cs, txDB := setupStore(t, runtime.WithEventHooks(hook))

	conv, completed := startRequest(t, cs, txDB)
	err := updateRequest(t, txDB, conv, completed, func(ctx context.Context, req conversation.Request) error {
		return req.AddResponse(ctx, jsonValue(t, `"done"`))
	})
	if !stderrors.Is(err, hook.fail) {
		t.Fatalf("respond = %v, want the hook's error", err)
	}
	if !requestActive(t, txDB, conv, completed) {
		t.Error("the request completed although its hook failed")
	}

	conv, cancelled := startRequest(t, cs, txDB)
	if err := cancel(t, txDB, conv, cancelled); !stderrors.Is(err, hook.fail) {
		t.Fatalf("cancel = %v, want the hook's error", err)
	}
	if !requestActive(t, txDB, conv, cancelled) {
		t.Error("the request was cancelled although its hook failed")
	}

	conv, failed := startRequest(t, cs, txDB)
	if err := updateRequest(t, txDB, conv, failed, func(ctx context.Context, req conversation.Request) error {
		return req.AddError(ctx, serializable.VString("it broke"))
	}); err != nil {
		t.Fatalf("fail = %v, want no error", err)
	}
	if requestActive(t, txDB, conv, failed) {
		t.Error("the request is still active after it failed")
	}
}
