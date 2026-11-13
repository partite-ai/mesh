package conversation

import (
	"context"

	"github.com/partite-ai/modelg"
)

func (q ConversationRequestQueries) GetConversationRequest(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, lockMode LockMode) (*ConversationRequest, error) {
	if _, ok := modelg.Unwrap[*modelg.PgxDB](q.getDb()); !ok {
		lockMode = LockModeNone
	}

	return q.getConversationRequest(ctx, conversationID, requestID, lockMode)
}

// FindRequestsOfConversationsWithStatus returns the requests with status of
// the conversations with these IDs. SQLite has one writer, so it takes no
// lock there.
func (q ConversationRequestQueries) FindRequestsOfConversationsWithStatus(ctx context.Context, conversationIDs []ConversationID, status ConversationRequestStatus, lockMode LockMode) ([]*RequestOfConversation, error) {
	if len(conversationIDs) == 0 {
		return nil, nil
	}
	if _, ok := modelg.Unwrap[*modelg.PgxDB](q.getDb()); !ok {
		lockMode = LockModeNone
	}
	values := make(modelg.InValues, len(conversationIDs))
	for i, id := range conversationIDs {
		values[i] = int64(id)
	}
	return q.findRequestsOfConversationsWithStatus(ctx, values, status, lockMode)
}
