package mesh

import (
	"context"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Checkpointer stores the checkpoints of a conversation. Checkpoints never
// change: each write adds a row. The writes run in the caller's transaction,
// and each returns checkpoint.ErrNotDue when the row it would add already
// exists: a second child of one checkpoint, or a second result of one action,
// or a second suspension of an action that waits.
type Checkpointer interface {
	AddCheckpoint(ctx context.Context, convo conversation.Conversation, cp *checkpoint.New) (checkpoint.ID, error)
	AddResult(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID, result *checkpoint.Result) error
	// AddSuspension records that an action waits for a response, with what it
	// waits for and the state it resumes with. A resumed action can suspend
	// again; one that waits already can't.
	AddSuspension(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID, actionID string, waitName string, state serializable.Value) error
	// AddResumeResponse records the response an action's latest suspension is resumed
	// with. It returns checkpoint.ErrNotDue when the action isn't waiting.
	AddResumeResponse(ctx context.Context, convo conversation.Conversation, cp checkpoint.ID, actionID string, response externaltool.ResumeResponse) error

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
