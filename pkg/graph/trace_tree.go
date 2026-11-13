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

// selectedTraceLevels reads which parts the requests field of ctx selects.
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

// traceRequests returns the requests of tr with the parts below them that the
// requests field of ctx selects, read with one query for each level.
func (r *Resolver) traceRequests(ctx context.Context, tr *trace.Trace) ([]*model.TraceRequest, error) {
	rows, err := r.requestQueries.FindByTraceID(ctx, tr.ID)
	if err != nil {
		return nil, err
	}
	requests := make([]*model.TraceRequest, len(rows))
	for i, row := range rows {
		requests[i] = &model.TraceRequest{TraceRequest: row}
	}

	levels := selectedTraceLevels(ctx)
	if levels.status || levels.statusData {
		if err := r.loadTraceStatuses(ctx, tr, requests, levels.statusData); err != nil {
			return nil, err
		}
	}
	if !levels.hops {
		return requests, nil
	}

	hopRows, err := r.hopQueries.FindByTraceID(ctx, tr.ID)
	if err != nil {
		return nil, err
	}
	hopsByRequest := make(map[trace.TraceRequestID][]*model.TraceHop, len(requests))
	hops := make([]*model.TraceHop, len(hopRows))
	for i, row := range hopRows {
		hops[i] = &model.TraceHop{TraceHop: row, Messages: []*model.TraceMessage{}}
		hopsByRequest[row.TraceRequestID] = append(hopsByRequest[row.TraceRequestID], hops[i])
	}
	for _, request := range requests {
		request.Hops = hopsByRequest[request.ID]
		if request.Hops == nil {
			request.Hops = []*model.TraceHop{}
		}
	}
	if !levels.messages {
		return requests, nil
	}

	messageRows, err := r.messageQueries.FindByTraceID(ctx, tr.ID)
	if err != nil {
		return nil, err
	}
	modelTraces := map[trace.TraceMessageID]*trace.TraceModel{}
	if levels.modelTraces {
		modelTraceRows, err := r.modelTraceQueries.FindByTraceID(ctx, tr.ID)
		if err != nil {
			return nil, err
		}
		for _, row := range modelTraceRows {
			modelTraces[row.TraceMessageID] = row
		}
	}
	hopsByID := make(map[trace.TraceHopID]*model.TraceHop, len(hops))
	for _, hop := range hops {
		hopsByID[hop.ID] = hop
	}
	for _, row := range messageRows {
		hop, ok := hopsByID[row.HopID]
		if !ok {
			continue
		}
		hop.Messages = append(hop.Messages, &model.TraceMessage{TraceMessage: row, ModelTrace: modelTraces[row.ID]})
	}
	return requests, nil
}

// loadTraceStatuses sets the status of each request of tr, and its status data
// when withData is set. A request whose conversation is in this database has
// the status of its conversation request, read with one query for the
// conversation. Any other, such as one a mesh with cloud config sent, has the
// status the mesh reported.
func (r *Resolver) loadTraceStatuses(ctx context.Context, tr *trace.Trace, requests []*model.TraceRequest, withData bool) error {
	byID := map[string]*conversation.ConversationRequest{}
	if convoID, err := common.ParseID[conversation.Conversation](tr.ConversationID); err == nil {
		rows, err := r.conversationRequestQueries.FindConversationRequestsByConversationID(ctx, convoID)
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
