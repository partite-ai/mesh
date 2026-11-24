package graph

import (
	"context"
	"fmt"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// traceLevels are the parts below a trace's requests that a query selects.
type traceLevels struct {
	status, statusData, hops, messages, modelTraces bool
}

// selectedTraceLevels reads which parts the request field of ctx selects.
func selectedTraceLevels(ctx context.Context) traceLevels {
	opCtx := graphql.GetOperationContext(ctx)
	var levels traceLevels
	for _, request := range graphql.CollectFieldsCtx(ctx, []string{"TraceRequest"}) {
		switch request.Name {
		case "status":
			levels.status = true
		case "statusData":
			levels.statusData = true
		case "hops":
			levels.hops = true
			for _, hop := range graphql.CollectFields(opCtx, request.Selections, []string{"TraceHop"}) {
				if hop.Name != "messages" {
					continue
				}
				levels.messages = true
				for _, message := range graphql.CollectFields(opCtx, hop.Selections, []string{"TraceMessage"}) {
					if message.Name == "modelTrace" {
						levels.modelTraces = true
					}
				}
			}
		}
	}
	return levels
}

// loadTraceStatuses sets the status of each request of tr, and its status data
// when withData is set. A request whose conversation is in this database has
// the status of its conversation request, read with one query for the
// conversation. Any other, such as one a mesh with cloud config sent, has the
// status the mesh reported.
func (r *Resolver) loadTraceStatuses(ctx context.Context, tr *trace.Trace, requests []*model.TraceRequest, withData bool) error {
	byID := map[string]*conversation.ConversationRequest{}
	if convoID, err := common.ParseID[conversation.Conversation](tr.ConversationID); err == nil {
		ids := make([]conversation.ConversationRequestID, 0, len(requests))
		for _, request := range requests {
			if id, err := common.ParseID[conversation.ConversationRequest](string(request.ConversationRequestID)); err == nil {
				ids = append(ids, id)
			}
		}
		rows, err := r.conversationRequestQueries.FindConversationRequestsByIDs(ctx, convoID, ids)
		if err != nil {
			return err
		}
		for _, row := range rows {
			byID[row.ID.ExternalRepresentation()] = row
		}
	}

	for _, request := range requests {
		convReq, ok := byID[string(request.ConversationRequestID)]
		if !ok {
			request.Status = reportedTraceRequestStatus(request.TraceRequest)
			if request.TraceRequest.Status.HasValue() {
				switch request.TraceRequest.Status.Value() {
				case trace.TraceRequestStatusCancelled, trace.TraceRequestStatusFailed:
					request.StatusData = request.TraceRequest.StatusData
				}
			}
			continue
		}
		request.Status = conversationRequestStatus(convReq.Status)
		if withData && (convReq.Status == conversation.ConversationRequestStatusCancelled || convReq.Status == conversation.ConversationRequestStatusFailed) {
			output, err := r.requestOutputQueries.FindLatestConversationRequestOutput(ctx, convReq.ConversationID, convReq.ID)
			if err != nil {
				return fmt.Errorf("failed to find latest conversation request output: %w", err)
			}
			request.StatusData = output.Data
		}
	}
	return nil
}

// conversationRequestStatus is the GraphQL status of a conversation request.
func conversationRequestStatus(status conversation.ConversationRequestStatus) *model.RequestStatus {
	var out model.RequestStatus
	switch status {
	case conversation.ConversationRequestStatusActive:
		out = model.RequestStatusActive
	case conversation.ConversationRequestComplete:
		out = model.RequestStatusComplete
	case conversation.ConversationRequestStatusCancelled:
		out = model.RequestStatusCancelled
	case conversation.ConversationRequestStatusFailed:
		out = model.RequestStatusFailed
	default:
		return nil
	}
	return &out
}
