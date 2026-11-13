package conversation

import (
	"context"

	"github.com/partite-ai/modelg"
)

// DeleteConversations deletes the conversations with these IDs, and returns
// the IDs of those there were.
func (q ConversationQueries) DeleteConversations(ctx context.Context, ids []ConversationID) ([]ConversationID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	values := make(modelg.InValues, len(ids))
	for i, id := range ids {
		values[i] = int64(id)
	}
	return q.deleteConversations(ctx, values)
}
