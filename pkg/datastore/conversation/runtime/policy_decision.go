package runtime

import (
	"context"
	"encoding/json"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/policy"
)

// PolicyDecisionStore keeps policy decisions in the conversation database.
type PolicyDecisionStore struct {
	db      *tx.DB
	queries convdb.PolicyDecisionQueries
}

func NewPolicyDecisionStore(db *tx.DB) *PolicyDecisionStore {
	return &PolicyDecisionStore{db: db, queries: convdb.NewPolicyDecisionQueries(db)}
}

func (s *PolicyDecisionStore) RecordDecision(ctx context.Context, decision *policy.Decision) error {
	trace, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	_, err = tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.queries.CreatePolicyDecision(ctx, decision.ID, string(decision.Action), string(decision.Outcome), trace, decision.DecidedAt)
	})
	return err
}

// GetDecision returns the trace of a recorded decision, or sql.ErrNoRows.
func (s *PolicyDecisionStore) GetDecision(ctx context.Context, decisionID string) (json.RawMessage, error) {
	return tx.DoTx(ctx, s.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (json.RawMessage, error) {
		decision, err := s.queries.GetPolicyDecision(ctx, decisionID)
		if err != nil {
			return nil, err
		}
		return decision.Trace, nil
	})
}
