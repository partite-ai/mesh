package main

import (
	"context"
	"fmt"
	"iter"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type memCheckpoint struct {
	id        checkpoint.ID
	nodeID    string
	responses []*checkpoint.ResponseLink
	nodeState serializable.Value
	actions   []*checkpoint.Action
}

func (cp *memCheckpoint) ID() checkpoint.ID {
	return cp.id
}

func (cp *memCheckpoint) NodeID() string {
	return cp.nodeID
}

func (cp *memCheckpoint) ResponseLinks() []*checkpoint.ResponseLink {
	return cp.responses
}

func (cp *memCheckpoint) NodeState() serializable.Value {
	return cp.nodeState
}

func (m *memCheckpoint) GetActionResults(ctx context.Context) (iter.Seq[checkpoint.ActionResult], error) {
	return func(yield func(checkpoint.ActionResult) bool) {
		for _, a := range m.actions {
			if !yield(checkpoint.NewSimpleActionResult(a.ActionID, a.Results, a.IsError)) {
				return
			}
		}
	}, nil
}

func (cp *memCheckpoint) CompleteAction(ctx context.Context, actionID string, results []serializable.Value, isError bool) (bool, error) {
	found := false
	for _, action := range cp.actions {
		if action.ActionID == actionID {
			action.Status = checkpoint.ActionStatusComplete
			action.Results = results
			action.IsError = isError
			found = true
		}
	}

	if !found {
		return false, fmt.Errorf("action not found: %s", actionID)
	}

	for _, action := range cp.actions {
		if action.Status != checkpoint.ActionStatusComplete {
			return false, nil
		}
	}

	return true, nil
}
