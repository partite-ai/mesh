package runtime_test

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/meshtest"
)

// meshStore is a conversation store in SQLite, as the mesh runs on it.
type meshStore struct {
	cs   *runtime.ConversationStore
	txDB *tx.DB
}

func newMeshStore(t *testing.T) meshtest.Store {
	cs, txDB := setupStore(t)
	return &meshStore{cs: cs, txDB: txDB}
}

func (s *meshStore) Checkpointer() mesh.Checkpointer { return s.cs.Checkpointer() }

func (s *meshStore) NewRequest(t *testing.T) (conversation.Conversation, conversation.RequestID) {
	conv, req := setupRequest(t, t.Context(), s.cs, s.txDB)
	return conv, conversation.RequestID(req.ID.ExternalRepresentation())
}

func (s *meshStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	_, err := tx.DoTx(ctx, s.txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	})
	return err
}

func TestCheckpointer(t *testing.T) {
	meshtest.TestCheckpointer(t, newMeshStore)
}

func TestRequestLock(t *testing.T) {
	meshtest.TestRequestLock(t, newMeshStore)
}
