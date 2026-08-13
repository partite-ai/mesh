package mesh

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ToolRequestHandler interface {
	HandleToolRequest(ctx context.Context, request *externaltool.CallRequest) error
}

type toolReplier struct {
	requestID      conversation.RequestID
	checkpointID   checkpoint.ID
	actionID       string
	shouldContinue bool
	response       *externaltool.CallResponse
}

func (r *toolReplier) Reply(response *externaltool.CallResponse) error {
	r.shouldContinue = true
	r.response = response
	return nil
}

func (r *toolReplier) GetResumeToken() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "requestID",
			Value: serializable.VString(r.requestID),
		},
		serializable.ObjectProperty{
			Key:   "checkpointID",
			Value: serializable.VString(r.checkpointID),
		},
		serializable.ObjectProperty{
			Key:   "actionID",
			Value: serializable.VString(r.actionID),
		},
	)
}
