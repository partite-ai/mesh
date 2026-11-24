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

// FindConversationRequestsByIDs returns only the requested members of a conversation.
func (q ConversationRequestQueries) FindConversationRequestsByIDs(ctx context.Context, conversationID ConversationID, requestIDs []ConversationRequestID) ([]*ConversationRequest, error) {
	if len(requestIDs) == 0 {
		return []*ConversationRequest{}, nil
	}
	values := make(modelg.InValues, len(requestIDs))
	for i, id := range requestIDs {
		values[i] = int64(id)
	}
	return q.findConversationRequestsByIDs(ctx, conversationID, values)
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
