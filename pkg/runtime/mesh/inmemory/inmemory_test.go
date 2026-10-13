package inmemory_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/meshtest"
)

// idConversation is a conversation the checkpointer knows only by its ID.
type idConversation struct {
	conversation.Conversation
	id string
}

func (c idConversation) ID() string { return c.id }

// store is the in-memory checkpointer, whose conversations are known only by
// their IDs.
type store struct {
	checkpointer *inmemory.Checkpointer
	next         int
}

func (s *store) Checkpointer() mesh.Checkpointer { return s.checkpointer }

func (s *store) NewRequest(*testing.T) (conversation.Conversation, conversation.RequestID) {
	s.next++
	return idConversation{id: fmt.Sprintf("conv-%d", s.next)}, conversation.RequestID(fmt.Sprintf("req-%d", s.next))
}

func (s *store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func TestCheckpointer(t *testing.T) {
	meshtest.TestCheckpointer(t, func(*testing.T) meshtest.Store {
		return &store{checkpointer: inmemory.NewCheckpointer()}
	})
}
