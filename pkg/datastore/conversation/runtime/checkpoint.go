package runtime

import (
	"context"
	"iter"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type checkpointAdapter struct {
	cp            *convdb.Checkpoint
	actionQueries convdb.CheckpointActionQueries
}

func (a *checkpointAdapter) ID() checkpoint.ID {
	return checkpoint.ID(a.cp.ID.ExternalRepresentation())
}

func (a *checkpointAdapter) NodeID() string {
	return a.cp.NodeID
}
func (a *checkpointAdapter) NodeState() serializable.Value {
	return a.cp.NodeState
}
func (a *checkpointAdapter) ResponseLinks() []*checkpoint.ResponseLink {
	return a.cp.ResponseLinks
}

func (m *checkpointAdapter) GetActionResults(ctx context.Context) (iter.Seq[checkpoint.ActionResult], error) {
	actions, err := m.actionQueries.FindCheckpointActionsByCheckpoint(ctx, m.cp.ID)
	if err != nil {
		return nil, err
	}

	var iterErr error
	return func(yield func(checkpoint.ActionResult) bool) {
		for _, a := range actions {
			results := make([]serializable.Value, 0, a.Results.LengthHint())
			for _, r := range a.Results.Items(&iterErr) {
				results = append(results, r)
			}
			if !yield(checkpoint.NewSimpleActionResult(a.ActionID, results, a.IsError)) {
				return
			}
		}
	}, iterErr
}

func (a *checkpointAdapter) CompleteAction(ctx context.Context, actionID string, results []serializable.Value, isError bool) (bool, error) {
	result, err := a.actionQueries.CompleteCheckpointAction(ctx, a.cp.ID, actionID, serializable.NewList(results...), isError)
	if err != nil {
		return false, err
	}

	return result.PendingCount == 0, nil
}
