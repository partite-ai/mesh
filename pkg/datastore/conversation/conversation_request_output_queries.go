package conversation

import (
	"context"

	"github.com/partite-ai/modelg"
)

// FindRequestStatusOutputs returns the outputs that give these requests their
// status: the outputs that end them, and the first openTaskLimit tasks of each
// that have no response. They come in the order they were written.
func (q ConversationRequestOutputQueries) FindRequestStatusOutputs(ctx context.Context, requestIDs []ConversationRequestID, openTaskLimit int) ([]*ConversationRequestOutput, error) {
	if len(requestIDs) == 0 {
		return nil, nil
	}
	values := make(modelg.InValues, len(requestIDs))
	for i, id := range requestIDs {
		values[i] = int64(id)
	}
	return q.findRequestStatusOutputs(ctx, values, openTaskLimit)
}
