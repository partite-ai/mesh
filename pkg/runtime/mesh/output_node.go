package mesh

import (
	"context"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

var outputNodeID NodeID = "$$output$$"

type outputNode struct {
}

var _ Node = &outputNode{}

func (n *outputNode) nodeID() NodeID {
	return outputNodeID
}

func (n *outputNode) enter(ctx context.Context, conversation conversation.Conversation, request conversation.Request, responses []*checkpoint.ResponseLink, input serializable.Value) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "entering output node", "id", n.nodeID())
	return input, nil, nil
}

func (n *outputNode) resume(ctx context.Context, convo conversation.Conversation, request conversation.Request, responses []*checkpoint.ResponseLink, state serializable.Value, results []nodeActionResult) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "resuming output node", "id", n.nodeID())
	trace.AddOutputMessage(ctx, results[0].results[0])

	if err := eventhooks.OnRequestComplete(ctx, results[0].results[0]); err != nil {
		return nil, nil, err
	}
	return nil, nil, request.AddResponse(ctx, results[0].results[0])
}
