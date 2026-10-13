package mesh

import (
	"context"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type NodeID string

// A Node is one kind of step in a mesh. Enter and resume run in a write
// transaction and make no calls outside the system: they write checkpoints and
// schedule work. The work a node schedules for itself is a step, which
// resolveStep turns into Work.
type Node interface {
	nodeID() NodeID

	// enter starts a node entry: it writes the entry checkpoint, then schedules
	// the node's first step or completes at once.
	enter(ctx context.Context, n *nodeContext, input serializable.Value, links []*checkpoint.ResponseLink) (checkpoint.ID, error)

	// resume runs when every action of cp has a result. It schedules the next
	// step, or finishes.
	resume(ctx context.Context, n *nodeContext, cp *checkpoint.State) error

	// resolveStep turns a step from cp into Work. It runs in a transaction and
	// only reads.
	resolveStep(ctx context.Context, n *nodeContext, cp *checkpoint.State) (Work, error)
}

// A nodeContext is what a node works with: the mesh, and the conversation and
// request the work belongs to. req is set only inside an update of the
// request; work is prepared without one.
type nodeContext struct {
	mesh  *Mesh
	convo conversation.Conversation
	reqID conversation.RequestID
	req   conversation.Request
}

func (n *nodeContext) requestID() conversation.RequestID {
	return n.reqID
}

func (n *nodeContext) addCheckpoint(ctx context.Context, cp *checkpoint.New) (checkpoint.ID, error) {
	cp.RequestID = n.requestID()
	id, err := n.mesh.checkpointer.AddCheckpoint(ctx, n.convo, cp)
	if err != nil {
		return "", err
	}
	trace.AddCheckpoint(ctx, id)
	return id, nil
}

func (n *nodeContext) dispatch(ctx context.Context, token checkpoint.ResumeToken, notBefore time.Time) error {
	return n.mesh.dispatcher.Dispatch(ctx, n.convo, n.requestID(), token, notBefore)
}
