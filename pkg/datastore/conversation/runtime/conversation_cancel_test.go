package runtime_test

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
)

func cancelRequest(ctx context.Context, txDB *tx.DB, conv *runtime.Conversation, req *convdb.ConversationRequest) error {
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.CancelRequest(ctx, conversation.RequestID(req.ID.ExternalRepresentation()))
	})
	return err
}

// TestCancelRequestEndsStream cancels a request while a stream waits on it.
// The stream gets a cancelled output and ends, and the request is cancelled.
func TestCancelRequestEndsStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	results := streamOutputs(ctx, cs, conv, req, runtime.LoadInNewTx(txDB))
	if first := <-results; first.err != nil || first.output.OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("first output: %+v", first)
	}

	if err := cancelRequest(ctx, txDB, conv, req); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	second := <-results
	if second.err != nil || second.output.OutputType != conversation.RequestOutputTypeCancelled {
		t.Fatalf("second output: %+v", second)
	}
	if _, more := <-results; more {
		t.Fatal("stream did not end after cancelled output")
	}

	requests, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.ConversationRequest, error) {
		return cs.GetConversationRequests(ctx, conv.InternalID)
	})
	if err != nil {
		t.Fatalf("get requests: %v", err)
	}
	if len(requests) != 1 || requests[0].Status != convdb.ConversationRequestStatusCancelled {
		t.Fatalf("request status: %+v", requests)
	}
}

// TestCancelRequestNotActive cancels a request that is already done. It is a
// conflict, and adds no output.
func TestCancelRequestNotActive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeResponse, `"done"`)

	err := cancelRequest(ctx, txDB, conv, req)
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryConflict {
		t.Fatalf("cancel error = %v, want a conflict", err)
	}
	if !stderrors.Is(err, conversation.ErrRequestNotActive) {
		t.Fatalf("cancel error = %v, want ErrRequestNotActive", err)
	}

	var types []conversation.RequestOutputType
	for output, err := range cs.GetRequestOutputs(ctx, conv.InternalID, req.ID, conversation.GetRequestOutputsOptionNonBlocking{}, runtime.LoadInNewTx(txDB)) {
		if err != nil {
			t.Fatalf("get outputs: %v", err)
		}
		types = append(types, output.OutputType)
	}
	if len(types) != 1 || types[0] != conversation.RequestOutputTypeResponse {
		t.Fatalf("outputs = %v, want only the response", types)
	}
}

// TestAnErrorOutputFailsTheRequest adds an error output to a request. The
// request is then failed.
func TestAnErrorOutputFailsTheRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeError, `"broke"`)

	if status := requestStatus(t, ctx, cs, txDB, conv); status != convdb.ConversationRequestStatusFailed {
		t.Fatalf("request status = %v, want failed", status)
	}
}

// TestAFailedRequestCannotBeCancelled cancels a request that has failed. It
// is a conflict, and the request stays failed.
func TestAFailedRequestCannotBeCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeError, `"broke"`)

	if err := cancelRequest(ctx, txDB, conv, req); !stderrors.Is(err, conversation.ErrRequestNotActive) {
		t.Fatalf("cancel error = %v, want ErrRequestNotActive", err)
	}
	if status := requestStatus(t, ctx, cs, txDB, conv); status != convdb.ConversationRequestStatusFailed {
		t.Fatalf("request status = %v, want failed", status)
	}
}

// requestStatus reads the status of the one request of the conversation.
func requestStatus(t *testing.T, ctx context.Context, cs *runtime.ConversationStore, txDB *tx.DB, conv *runtime.Conversation) convdb.ConversationRequestStatus {
	t.Helper()
	requests, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.ConversationRequest, error) {
		return cs.GetConversationRequests(ctx, conv.InternalID)
	})
	if err != nil || len(requests) != 1 {
		t.Fatalf("get requests: %v, %v", requests, err)
	}
	return requests[0].Status
}

// TestUpdateRequestNotActive updates a request that is already done. It
// returns ErrRequestNotActive and does not run the updater.
func TestUpdateRequestNotActive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeResponse, `"done"`)

	updaterRan := false
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.UpdateRequest(ctx, conversation.RequestID(req.ID.ExternalRepresentation()), func(ctx context.Context, r conversation.Request) error {
			updaterRan = true
			return nil
		})
	})
	if !stderrors.Is(err, conversation.ErrRequestNotActive) {
		t.Fatalf("update error = %v, want ErrRequestNotActive", err)
	}
	if updaterRan {
		t.Fatal("updater ran for an inactive request")
	}
}
