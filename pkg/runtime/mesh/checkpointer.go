package mesh

import (
	"context"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Checkpointer stores the checkpoints of a conversation. Checkpoints never
// change: each write adds a row. The writes run in the caller's transaction,
// and each returns checkpoint.ErrNotDue when the row it would add already
// exists: a second child of one checkpoint, or a second result or suspension
// of one action.
type Checkpointer interface {
	AddCheckpoint(ctx context.Context, convo conversation.Conversation, cp *checkpoint.New) (checkpoint.ID, error)
	AddResult(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID, result *checkpoint.Result) error
	AddSuspension(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID, actionID string) error

	// Load returns a checkpoint of the conversation with what has happened to
	// its actions. A checkpoint of another conversation is not found.
	Load(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID) (*checkpoint.State, error)

	// History returns the parts of the node entry up to and including cp, in
	// order.
	History(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID) ([]serializable.Value, error)

	// CountSteps counts the steps a request has taken that did not fail.
	CountSteps(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (int, error)
}

// A Dispatcher schedules work. Dispatch runs in the caller's transaction, and
// the work is delivered only if that transaction commits, no earlier than
// notBefore.
type Dispatcher interface {
	Dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, token checkpoint.ResumeToken, notBefore time.Time) error
}
