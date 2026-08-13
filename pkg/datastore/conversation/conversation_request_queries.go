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
