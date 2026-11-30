package graph

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

type requestCursor struct {
	Version   int    `json:"v"`
	TraceID   string `json:"traceID"`
	RequestID string `json:"requestID"`
}

func encodeRequestCursor(traceID trace.TraceID, requestID trace.TraceRequestID) string {
	b, _ := json.Marshal(requestCursor{1, traceID.ExternalRepresentation(), requestID.ExternalRepresentation()})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeRequestCursor(value string, traceID trace.TraceID) (trace.TraceRequestID, error) {
	b, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, fmt.Errorf("invalid request cursor")
	}
	var cursor requestCursor
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil || cursor.Version != 1 || cursor.TraceID != traceID.ExternalRepresentation() {
		return 0, fmt.Errorf("invalid request cursor")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return 0, fmt.Errorf("invalid request cursor")
	}
	id, err := common.ParseID[trace.TraceRequest](cursor.RequestID)
	if err != nil {
		return 0, fmt.Errorf("invalid request cursor")
	}
	return id, nil
}

func (r *Resolver) traceRequestDurations(ctx context.Context, traceID trace.TraceID, requests []*trace.TraceRequest) (map[trace.TraceRequestID]*float64, error) {
	out := make(map[trace.TraceRequestID]*float64, len(requests))
	if len(requests) == 0 {
		return out, nil
	}
	ids := make(modelg.InValues, len(requests))
	for i, request := range requests {
		ids[i] = int64(request.ID)
	}
	rows, err := r.requestQueries.FindRequestDurations(ctx, traceID, &trace.TraceRequestLookupParams{RequestIDs: ids})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if !row.LatestMessageAt.HasValue() {
			continue
		}
		ms := row.LatestMessageAt.Value().UnixMilli() - row.CreatedAt.UnixMilli()
		if ms < 0 {
			ms = 0
		}
		value := float64(ms)
		out[row.RequestID] = &value
	}
	return out, nil
}

func (r *Resolver) traceRequestUsage(ctx context.Context, traceID trace.TraceID, requests []*trace.TraceRequest) (map[trace.TraceRequestID]*float64, map[trace.TraceRequestID]*model.Tokens, error) {
	costs := make(map[trace.TraceRequestID]*float64, len(requests))
	tokens := make(map[trace.TraceRequestID]*model.Tokens, len(requests))
	if len(requests) == 0 {
		return costs, tokens, nil
	}
	ids := make(modelg.InValues, len(requests))
	for i, request := range requests {
		ids[i] = int64(request.ID)
	}
	rows, err := r.requestQueries.FindRequestCosts(ctx, traceID, &trace.TraceRequestLookupParams{RequestIDs: ids})
	if err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		if row.CostTotal.HasValue() {
			value := row.CostTotal.Value()
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, nil, fmt.Errorf("request cost is not finite")
			}
			costs[row.RequestID] = &value
		}
		value := func(v optional.Optional[int]) *int {
			if !v.HasValue() {
				return nil
			}
			n := v.Value()
			return &n
		}
		t := &model.Tokens{Input: value(row.TokensIn), Output: value(row.TokensOut), Total: value(row.TokensTotal), Uncached: value(row.TokensUncachedIn), CacheRead: value(row.TokensCacheRead), CacheWrite: value(row.TokensCacheWrite), Reasoning: value(row.TokensReasoning)}
		if t.Input != nil || t.Output != nil || t.Total != nil || t.Uncached != nil || t.CacheRead != nil || t.CacheWrite != nil || t.Reasoning != nil {
			tokens[row.RequestID] = t
		}
	}
	return costs, tokens, nil
}

func summarySelectedFields(ctx context.Context) (duration, status, statusData, cost, tokens bool) {
	op := graphql.GetOperationContext(ctx)
	for _, edges := range graphql.CollectFieldsCtx(ctx, []string{"TraceRequestSummaryConnection"}) {
		if edges.Name != "edges" {
			continue
		}
		for _, node := range graphql.CollectFields(op, edges.Selections, []string{"TraceRequestSummaryEdge"}) {
			if node.Name != "node" {
				continue
			}
			for _, field := range graphql.CollectFields(op, node.Selections, []string{"TraceRequestSummary"}) {
				switch field.Name {
				case "durationMs":
					duration = true
				case "status":
					status = true
				case "statusData":
					statusData = true
				case "costTotal":
					cost = true
				case "tokens":
					tokens = true
				}
			}
		}
	}
	return duration, status, statusData, cost, tokens
}

func (r *Resolver) requestSummaryPage(ctx context.Context, tr *trace.Trace, first int, after *string) (*model.TraceRequestSummaryConnection, error) {
	if first < 1 || first > 50 {
		return nil, fmt.Errorf("first must be between 1 and 50")
	}
	var cursor optional.Optional[trace.TraceRequestID]
	var previous bool
	if after != nil {
		id, err := decodeRequestCursor(*after, tr.ID)
		if err != nil {
			return nil, err
		}
		cursor = optional.Of(id)
		n, err := r.requestQueries.CountRequestsBefore(ctx, tr.ID, id)
		if err != nil {
			return nil, err
		}
		previous = n > 0
		if !previous {
			row, err := r.requestQueries.FindByID(ctx, id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			previous = err == nil && row.TraceID == tr.ID
		}
	}
	total, err := r.requestQueries.CountRequests(ctx, tr.ID)
	if err != nil {
		return nil, err
	}
	if total > math.MaxInt32 {
		return nil, fmt.Errorf("trace request count exceeds GraphQL Int range")
	}
	rows, err := r.requestQueries.FindRequestPage(ctx, tr.ID, cursor, first+1)
	if err != nil {
		return nil, err
	}
	next := len(rows) > first
	if next {
		rows = rows[:first]
	}
	index := 0
	if len(rows) > 0 {
		index, err = r.requestQueries.CountRequestsBefore(ctx, tr.ID, rows[0].ID)
		if err != nil {
			return nil, err
		}
	}
	requests := make([]*model.TraceRequest, len(rows))
	for i, row := range rows {
		requests[i] = &model.TraceRequest{TraceRequest: row}
	}
	wantsDuration, wantsStatus, wantsStatusData, wantsCost, wantsTokens := summarySelectedFields(ctx)
	if wantsStatus || wantsStatusData {
		if err := r.loadTraceStatuses(ctx, tr, requests, wantsStatusData); err != nil {
			return nil, err
		}
	}
	var durations map[trace.TraceRequestID]*float64
	if wantsDuration {
		durations, err = r.traceRequestDurations(ctx, tr.ID, rows)
		if err != nil {
			return nil, err
		}
	}
	var costs map[trace.TraceRequestID]*float64
	var tokens map[trace.TraceRequestID]*model.Tokens
	if wantsCost || wantsTokens {
		costs, tokens, err = r.traceRequestUsage(ctx, tr.ID, rows)
		if err != nil {
			return nil, err
		}
	}
	connection := &model.TraceRequestSummaryConnection{TotalCount: total, PageInfo: &model.PageInfo{HasPreviousPage: previous, HasNextPage: next}, Edges: make([]*model.TraceRequestSummaryEdge, 0, len(rows))}
	for i, req := range requests {
		cursor := encodeRequestCursor(tr.ID, req.ID)
		connection.Edges = append(connection.Edges, &model.TraceRequestSummaryEdge{Cursor: cursor, Node: &model.TraceRequestSummary{
			ID: req.ID, ConversationRequestID: string(req.ConversationRequestID), CreatedAt: req.CreatedAt,
			Status: req.Status, StatusData: req.StatusData, Index: index + i, DurationMs: durations[req.ID], CostTotal: costs[req.ID], Tokens: tokens[req.ID],
		}})
	}
	if len(connection.Edges) != 0 {
		connection.PageInfo.StartCursor = &connection.Edges[0].Cursor
		connection.PageInfo.EndCursor = &connection.Edges[len(connection.Edges)-1].Cursor
	}
	return connection, nil
}

func (r *Resolver) traceCostTotal(ctx context.Context, id trace.TraceID) (*float64, error) {
	row, err := r.traceQueries.FindTraceCostTotal(ctx, id)
	if err != nil {
		return nil, err
	}
	if !row.CostTotal.HasValue() {
		return nil, nil
	}
	value := row.CostTotal.Value()
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("trace cost is not finite")
	}
	return &value, nil
}

func (r *Resolver) findTraceRequest(ctx context.Context, traceID *trace.TraceID, index *int, requestID *trace.TraceRequestID, conversationID *string) (*model.TraceRequest, error) {
	count := 0
	if index != nil {
		count++
	}
	if requestID != nil {
		count++
	}
	if conversationID != nil {
		count++
	}
	if count != 1 || (traceID == nil && requestID == nil) || (index != nil && *index < 0) || (conversationID != nil && *conversationID == "") {
		return nil, fmt.Errorf("provide exactly one valid request selector and the required trace ID")
	}
	var req *trace.TraceRequest
	var err error
	switch {
	case requestID != nil:
		req, err = r.requestQueries.FindByID(ctx, *requestID)
	case index != nil:
		req, err = r.requestQueries.FindRequestByIndex(ctx, *traceID, *index)
	default:
		req, err = r.requestQueries.FindRequestByScopedConversationID(ctx, *traceID, conversation.RequestID(*conversationID))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if traceID != nil && req.TraceID != *traceID {
		return nil, nil
	}
	tr, err := r.traceQueries.FindTraceByID(ctx, req.TraceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result := &model.TraceRequest{TraceRequest: req, Hops: []*model.TraceHop{}}
	levels := selectedTraceLevels(ctx)
	if levels.status || levels.statusData {
		if err := r.loadTraceStatuses(ctx, tr, []*model.TraceRequest{result}, levels.statusData); err != nil {
			return nil, err
		}
	}
	if !levels.hops {
		return result, nil
	}
	hops, err := r.hopQueries.FindByTraceRequestID(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[trace.TraceHopID]*model.TraceHop, len(hops))
	for _, hop := range hops {
		item := &model.TraceHop{TraceHop: hop, Messages: []*model.TraceMessage{}}
		result.Hops = append(result.Hops, item)
		byID[hop.ID] = item
	}
	if !levels.messages {
		return result, nil
	}
	messages, err := r.messageQueries.FindByTraceRequestID(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	models := map[trace.TraceMessageID]*trace.TraceModel{}
	if levels.modelTraces {
		rows, err := r.modelTraceQueries.FindByTraceRequestID(ctx, req.ID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			models[row.TraceMessageID] = row
		}
	}
	for _, message := range messages {
		if hop := byID[message.HopID]; hop != nil {
			hop.Messages = append(hop.Messages, &model.TraceMessage{TraceMessage: message, ModelTrace: models[message.ID]})
		}
	}
	return result, nil
}
