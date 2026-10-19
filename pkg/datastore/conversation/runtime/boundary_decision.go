package runtime

import (
	"context"
	"encoding/json"

	"github.com/partite-ai/mesh/pkg/boundary"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// BoundaryDecisionStore keeps boundary decisions in the conversation database.
type BoundaryDecisionStore struct {
	db      *tx.DB
	queries convdb.BoundaryDecisionQueries
}

func NewBoundaryDecisionStore(db *tx.DB) *BoundaryDecisionStore {
	return &BoundaryDecisionStore{db: db, queries: convdb.NewBoundaryDecisionQueries(db)}
}

func (s *BoundaryDecisionStore) RecordDecision(ctx context.Context, decision *boundary.Decision) error {
	trace, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	_, err = tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.queries.CreateBoundaryDecision(ctx, decision.ID, string(decision.Action), string(decision.Outcome), trace, decision.DecidedAt)
	})
	return err
}

// GetDecision returns the trace of a recorded decision, or sql.ErrNoRows.
func (s *BoundaryDecisionStore) GetDecision(ctx context.Context, decisionID string) (json.RawMessage, error) {
	return tx.DoTx(ctx, s.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (json.RawMessage, error) {
		decision, err := s.queries.GetBoundaryDecision(ctx, decisionID)
		if err != nil {
			return nil, err
		}
		return decision.Trace, nil
	})
}
