package graph

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtconversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// cancelHook keeps the requests it hears were cancelled.
type cancelHook struct{ cancelled []rtconversation.RequestID }

func (h *cancelHook) OnRequestCancelled(_ context.Context, _ rtconversation.Conversation, requestID rtconversation.RequestID) error {
	h.cancelled = append(h.cancelled, requestID)
	return nil
}

// Deleting a conversation cancels its active requests first, so each ends as
// any cancelled request does and what it used is reported. Requests that
// already ended are left alone.
func TestDeletingAConversationCancelsItsActiveRequests(t *testing.T) {
	txDB := setupTraceDB(t)
	hook := &cancelHook{}
	store := convruntime.NewConversationStore(txDB, nil, nil, convruntime.WithEventHooks(hook))
	r := &Resolver{conversations: store}

	type created struct {
		convo  *convruntime.Conversation
		active *conversation.ConversationRequest
	}
	made, err := inTx(t, txDB, func(ctx context.Context) (created, error) {
		convo, err := store.NewConversation(ctx, "mesh", "version")
		if err != nil {
			return created{}, err
		}
		requests := conversation.NewConversationRequestQueries(txDB)
		if _, err := requests.CreateConversationRequest(ctx, &conversation.ConversationRequestCreateParams{
			ConversationID: convo.InternalID, Request: serializable.VString("done"), Status: conversation.ConversationRequestComplete,
		}); err != nil {
			return created{}, err
		}
		active, err := requests.CreateConversationRequest(ctx, &conversation.ConversationRequestCreateParams{
			ConversationID: convo.InternalID, Request: serializable.VString("waiting"), Status: conversation.ConversationRequestStatusActive,
		})
		return created{convo, active}, err
	})
	if err != nil {
		t.Fatal(err)
	}

	// An ID of no conversation is left out of what was deleted.
	missing := conversation.ConversationID(999999).ExternalRepresentation()
	deleted, err := inTx(t, txDB, func(ctx context.Context) (*model.DeleteResults, error) {
		return r.Mutation().DeleteConversations(ctx, []string{made.convo.ID(), missing})
	})
	if err != nil {
		t.Fatalf("DeleteConversations: %v", err)
	}
	if len(deleted.Ids) != 1 || deleted.Ids[0] != made.convo.ID() {
		t.Errorf("deleted %v, want only %s", deleted.Ids, made.convo.ID())
	}

	if len(hook.cancelled) != 1 || hook.cancelled[0] != rtconversation.RequestID(made.active.ID.ExternalRepresentation()) {
		t.Errorf("cancelled %v, want only the active request", hook.cancelled)
	}
	if _, err := inTx(t, txDB, func(ctx context.Context) (any, error) {
		return conversation.NewConversationQueries(txDB).GetConversation(ctx, made.convo.InternalID)
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the conversation: err = %v, want it deleted", err)
	}
}
