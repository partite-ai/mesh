package conversation

import (
	"context"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func (q *CheckpointActionQueries) CompleteCheckpointAction(ctx context.Context, checkpointID CheckpointID, actionID string, results serializable.VList, isError bool) (*CompleteCheckpointActionResult, error) {
	if err := q.completeCheckpointAction(ctx, checkpointID, actionID, results, isError); err != nil {
		return nil, err
	}
	pendingCount, err := q.getPendingCount(ctx, checkpointID)
	if err != nil {
		return nil, err
	}
	return &CompleteCheckpointActionResult{PendingCount: pendingCount}, nil
}
