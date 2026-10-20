package conversation

import (
	"context"
	"database/sql"
	"errors"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// AddCheckpoint writes a checkpoint. It reports false when the checkpoint's
// parent already has a child, and writes nothing.
func (q CheckpointQueries) AddCheckpoint(ctx context.Context, params *CheckpointCreateParams) (*Checkpoint, bool, error) {
	cp, err := q.CreateCheckpoint(ctx, params)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return cp, true, nil
}

func (q CheckpointQueries) HasChild(ctx context.Context, checkpointID CheckpointID) (bool, error) {
	n, err := q.countChildren(ctx, checkpointID)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// History returns the parts of a node entry up to a depth, in order.
func (q CheckpointQueries) History(ctx context.Context, entryID CheckpointID, depth int) ([]serializable.Value, error) {
	rows, err := q.findHistory(ctx, entryID, depth)
	if err != nil {
		return nil, err
	}
	parts := make([]serializable.Value, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, row.Part)
	}
	return parts, nil
}

// CountSteps counts the steps a request has taken that did not fail.
func (q CheckpointQueries) CountSteps(ctx context.Context, requestID ConversationRequestID) (int, error) {
	return q.countSteps(ctx, requestID)
}

func (q CheckpointPartQueries) AddParts(ctx context.Context, checkpointID CheckpointID, parts []serializable.Value) error {
	for i, part := range parts {
		if err := q.insertCheckpointPart(ctx, checkpointID, i, part); err != nil {
			return err
		}
	}
	return nil
}

// AddResult writes an action's result. It reports false when the action
// already has one, and writes nothing.
func (q CheckpointActionResultQueries) AddResult(ctx context.Context, checkpointID CheckpointID, actionID string, results serializable.VList, isError bool) (bool, error) {
	_, err := q.insertCheckpointActionResult(ctx, checkpointID, actionID, results, isError)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (q CheckpointActionResultQueries) FindResults(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionResult, error) {
	return q.findCheckpointActionResults(ctx, checkpointID)
}

// AddSuspension records the seq'th suspension of an action. It reports false
// when that suspension is already written, and writes nothing.
func (q CheckpointActionSuspensionQueries) AddSuspension(ctx context.Context, checkpointID CheckpointID, actionID string, seq int, waitName string, state serializable.Value) (bool, error) {
	_, err := q.insertCheckpointActionSuspension(ctx, checkpointID, actionID, seq, waitName, state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (q CheckpointActionSuspensionQueries) FindSuspensions(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionSuspension, error) {
	return q.findCheckpointActionSuspensions(ctx, checkpointID)
}

// AddResumeResponse records the response the seq'th suspension of an action is
// resumed with. It reports false when that suspension already has one, and
// writes nothing.
func (q CheckpointActionResumeResponseQueries) AddResumeResponse(ctx context.Context, checkpointID CheckpointID, actionID string, seq int, response serializable.Value, isError bool) (bool, error) {
	_, err := q.insertCheckpointActionResumeResponse(ctx, checkpointID, actionID, seq, response, isError)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (q CheckpointActionResumeResponseQueries) FindResumeResponses(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionResumeResponse, error) {
	return q.findCheckpointActionResumeResponses(ctx, checkpointID)
}
