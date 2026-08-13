package mesh

import (
	"context"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type NodeID string
type Node interface {
	nodeID() NodeID
	enter(ctx context.Context, conversation conversation.Conversation, request conversation.Request, responseLinks []*checkpoint.ResponseLink, input serializable.Value) (serializable.Value, []nodeAction, error)
	resume(ctx context.Context, conversation conversation.Conversation, request conversation.Request, responseLinks []*checkpoint.ResponseLink, state serializable.Value, results []nodeActionResult) (serializable.Value, []nodeAction, error)
}

type nodeAction interface {
	actionID() string
	isFinal() bool
	actionType() checkpoint.ActionType
	input() serializable.Value
	target() serializable.Value
	dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, dispatcher ActionDispatcher) error
}

type nodeActionResult struct {
	id      string
	results []serializable.Value
	isError bool
}

type traversalAction struct {
	id      string
	link    *link
	message serializable.VMap
}

var _ nodeAction = &traversalAction{}

func (a *traversalAction) actionID() string {
	return a.id
}

func (a *traversalAction) isFinal() bool {
	return a.link.transfersControl
}

func (a *traversalAction) actionType() checkpoint.ActionType {
	return checkpoint.ActionTypeExecuteAgent
}

func (a *traversalAction) input() serializable.Value {
	return a.message
}

func (a *traversalAction) target() serializable.Value {
	return serializable.VString(a.link.id)
}

func (a *traversalAction) dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, dispatcher ActionDispatcher) error {
	return dispatcher.DispatchTraverseLinkAction(ctx, convo, requestID, checkpointID, a.id, a.link.id, a.message)
}

type callToolAction struct {
	id      string
	toolURL *url.URL
	message serializable.VMap
}

var _ nodeAction = &callToolAction{}

func (a *callToolAction) actionID() string {
	return a.id
}

func (a *callToolAction) isFinal() bool {
	return false
}

func (a *callToolAction) actionType() checkpoint.ActionType {
	return checkpoint.ActionTypeCallTool
}

func (a *callToolAction) input() serializable.Value {
	return a.message
}

func (a *callToolAction) target() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "url",
			Value: serializable.VString(a.toolURL.String()),
		},
	)
}

func (a *callToolAction) dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, dispatcher ActionDispatcher) error {
	return dispatcher.DispatchCallToolAction(ctx, convo, requestID, checkpointID, a.id, a.toolURL, a.message)
}

type respondAction struct {
	id           string
	responseLink *checkpoint.ResponseLink
	results      []serializable.Value
	isError      bool
}

var _ nodeAction = &respondAction{}

func (a *respondAction) actionID() string {
	return a.id
}

func (a *respondAction) isFinal() bool {
	return true
}

func (a *respondAction) actionType() checkpoint.ActionType {
	return checkpoint.ActionTypeRespond
}

func (a *respondAction) input() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "results",
			Value: serializable.NewList(a.results...),
		},
		serializable.ObjectProperty{
			Key:   "is_error",
			Value: serializable.VBool(a.isError),
		},
	)
}

func (a *respondAction) target() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "link_id",
			Value: serializable.VString(a.responseLink.LinkID),
		},
		serializable.ObjectProperty{
			Key:   "checkpoint_id",
			Value: serializable.VString(a.responseLink.CompletedCheckpointID),
		},
		serializable.ObjectProperty{
			Key:   "action_id",
			Value: serializable.VString(a.responseLink.CompletedActionID),
		},
	)
}

func (a *respondAction) dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, checkpointID checkpoint.ID, dispatcher ActionDispatcher) error {
	return dispatcher.DispatchCompleteAction(ctx, convo, requestID, a.responseLink.CompletedCheckpointID, a.responseLink.CompletedActionID, a.results, a.isError)
}
