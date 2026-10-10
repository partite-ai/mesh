package graph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// The helpers below read what the trace wrote for the two parts that memory
// puts in a prompt. A trace holds them as the records and turns themselves, so
// a reader gets them back the way the agent was given them rather than as the
// text one model was sent.

// traceMemoryPart reads one block of records memory put in the prompt.
func traceMemoryPart(block map[string]any) *model.MemoryPart {
	out := &model.MemoryPart{
		Description: traceOptionalString(block["description"]),
		Records:     []*model.MemoryRecordPart{},
	}
	rows, ok := block["records"].([]any)
	if !ok {
		return out
	}
	for _, row := range rows {
		record, ok := row.(map[string]any)
		if !ok {
			continue
		}
		out.Records = append(out.Records, &model.MemoryRecordPart{
			Kind:    traceString(record["kind"]),
			Text:    traceString(record["text"]),
			ID:      traceOptionalString(record["id"]),
			Topic:   traceOptionalString(record["topic"]),
			Speaker: traceOptionalString(record["speaker"]),
			At:      traceOptionalTime(record["at"]),
			From:    traceOptionalTime(record["from"]),
			Until:   traceOptionalTime(record["until"]),
		})
	}
	return out
}

// traceConversationHistoryPart reads one block of turns put in the prompt.
func traceConversationHistoryPart(block map[string]any) *model.ConversationHistoryPart {
	out := &model.ConversationHistoryPart{Turns: []*model.ConversationTurnPart{}}
	rows, ok := block["turns"].([]any)
	if !ok {
		return out
	}
	for _, row := range rows {
		turn, ok := row.(map[string]any)
		if !ok {
			continue
		}
		out.Turns = append(out.Turns, &model.ConversationTurnPart{
			Role:     traceString(turn["role"]),
			Content:  traceString(turn["content"]),
			Sequence: traceInt(turn["sequence"]),
			Name:     traceOptionalString(turn["name"]),
			At:       traceOptionalTime(turn["at"]),
			Partial:  traceBool(turn["partial"]),
		})
	}
	return out
}

func traceString(v any) string {
	s, _ := v.(string)
	return s
}

// traceOptionalString is a field a record may not hold, which the trace wrote
// as the empty string.
func traceOptionalString(v any) *string {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	return &s
}

// traceOptionalTime reads a time the trace wrote in RFC 3339, and nothing for
// a time that was unset or cannot be read.
func traceOptionalTime(v any) *time.Time {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &at
}

func traceInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func traceBool(v any) bool {
	b, _ := v.(bool)
	return b
}

// conversationRequestOfTrace returns the conversation request a trace
// request records, or nil if that request is not in this database.
//
// A trace from a mesh in cloud configuration mode is stored in the cloud,
// but its conversation stays on the mesh. Its ids were encoded by the mesh,
// possibly with a different key, so they may not decode here either.
func (r *Resolver) conversationRequestOfTrace(ctx context.Context, obj *trace.TraceRequest) (*conversation.ConversationRequest, error) {
	tr, err := r.traceQueries.FindTraceByID(ctx, obj.TraceID)
	if err != nil {
		return nil, fmt.Errorf("failed to find trace by ID: %w", err)
	}
	convoID, err := common.ParseID[conversation.Conversation](tr.ConversationID)
	if err != nil {
		return nil, nil
	}
	reqID, err := common.ParseID[conversation.ConversationRequest](string(obj.ConversationRequestID))
	if err != nil {
		return nil, nil
	}
	req, err := r.conversationRequestQueries.GetConversationRequest(ctx, convoID, reqID, conversation.LockModeNone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find request by conversation request ID: %w", err)
	}
	return req, nil
}

// reportedTraceRequestStatus is the status the mesh reported for a trace
// request whose conversation is not in this database. It is nil for a trace
// recorded before status was kept.
func reportedTraceRequestStatus(obj *trace.TraceRequest) *model.RequestStatus {
	if !obj.Status.HasValue() {
		return nil
	}
	var rv model.RequestStatus
	switch obj.Status.Value() {
	case trace.TraceRequestStatusActive:
		rv = model.RequestStatusActive
	case trace.TraceRequestStatusComplete:
		rv = model.RequestStatusComplete
	case trace.TraceRequestStatusCancelled:
		rv = model.RequestStatusCancelled
	default:
		return nil
	}
	return &rv
}
