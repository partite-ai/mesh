package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type memoryStore struct {
	db        *tx.DB
	convID    convdb.ConversationID
	requestID conversation.RequestID
	nodeID    string
	q         convdb.MemoryValueQueries
}

type void struct{}

func (s *memoryStore) Get(ctx context.Context, scope memory.Scope, key string) (serializable.Value, error) {
	return tx.DoTx(ctx, s.db, &tx.Opts{NestedTransaction: true}, func(ctx context.Context) (serializable.Value, error) {
		slot, err := s.q.FindMemoryValueInConversation(ctx, s.convID, scope, s.memoryKey(scope, key))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}

		return slot, nil
	})
}

func (s *memoryStore) Set(ctx context.Context, scope memory.Scope, key string, value serializable.Value) error {
	_, err := tx.DoTx(ctx, s.db, &tx.Opts{NestedTransaction: true}, func(ctx context.Context) (void, error) {
		return void{}, s.q.UpsertMemoryValue(ctx, &convdb.MemoryValueCreateParams{
			ConversationID: s.convID,
			Scope:          scope,
			Key:            s.memoryKey(scope, key),
			Value:          value,
		})
	})
	return err
}
func (s *memoryStore) Clear(ctx context.Context, scope memory.Scope, key string) error {
	_, err := tx.DoTx(ctx, s.db, &tx.Opts{NestedTransaction: true}, func(ctx context.Context) (void, error) {
		return void{}, s.q.ClearMemoryValueInConversation(ctx, s.convID, scope, s.memoryKey(scope, key))
	})
	return err
}

func (s *memoryStore) memoryKey(scope memory.Scope, key string) string {
	switch scope {
	case memory.ScopeGlobal:
		return fmt.Sprintf("global:%s", key)
	case memory.ScopeLocal:
		return fmt.Sprintf("local:%s:%s", s.nodeID, key)
	case memory.ScopeRequest:
		return fmt.Sprintf("request:%s:%s", s.requestID, key)
	default:
		panic(fmt.Sprintf("unknown memory scope: %v", scope))
	}
}
