package mesh

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

var outputNodeID NodeID = "$$output$$"

// The output node is the root of a request. Its one action is the request's
// input link; the response to that link is the response to the request.
type outputNode struct {
}

var _ Node = &outputNode{}

func (n *outputNode) nodeID() NodeID {
	return outputNodeID
}

func (n *outputNode) enter(context.Context, *nodeContext, serializable.Value, []*checkpoint.ResponseLink) (checkpoint.ID, error) {
	return "", fmt.Errorf("the output node is not entered through a link")
}

func (n *outputNode) resume(ctx context.Context, nc *nodeContext, cp *checkpoint.State) error {
	log.Debug(ctx, "resuming output node", "id", n.nodeID())
	result, ok := cp.Results[startActionID]
	if !ok || len(result.Results) == 0 {
		return fmt.Errorf("request %s finished without a response", nc.requestID())
	}
	response := result.Results[0]
	trace.AddOutputMessage(ctx, response)

	if err := eventhooks.OnRequestComplete(ctx, response); err != nil {
		return err
	}
	return nc.req.AddResponse(ctx, response)
}

func (n *outputNode) resolveStep(context.Context, *nodeContext, *checkpoint.State) (Work, error) {
	return nil, fmt.Errorf("the output node takes no steps")
}
