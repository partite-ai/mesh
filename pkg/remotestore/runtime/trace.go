package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	tracesvc "github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

// TraceRemoteClient is the HTTP implementation of trace.TraceRemote. Each
// method emits one request to the cloud's /remotestore/trace/* endpoints.
// The trace package wraps this in a remoteTraceProvider (via
// trace.NewRemoteProvider) so the rest of pkg/trace stays HTTP-agnostic.
//
// It passes the cloud's IDs through as they came and never decodes them,
// because the cloud encrypts IDs with its own key.
type TraceRemoteClient struct {
	rsc *remoteStoreClient
}

func NewTraceRemoteClient(serverURL *url.URL, apiKeyID, apiKeySecret string) *TraceRemoteClient {
	return &TraceRemoteClient{rsc: &remoteStoreClient{
		baseURL: serverURL, apiKeyID: apiKeyID, apiKeySecret: apiKeySecret,
	}}
}

var _ tracesvc.TraceRemote = (*TraceRemoteClient)(nil)

// Endpoint paths below are relative to the base URL the caller passes in
// (typically <cloud>/remotestore/trace/). The cloud-side TraceAPI mounts
// at that prefix and routes the same shape of paths.

func (p *TraceRemoteClient) StartTrace(ctx context.Context, conversationID string, meshVersionID string) error {
	body := remotestore.StartTraceRequest{
		ConversationID: conversationID,
		MeshVersionID:  meshVersionID,
	}
	if err := p.rsc.Post(ctx, requestInfo{Path: "start"}, body); err != nil {
		return fmt.Errorf("remote trace: start trace: %w", err)
	}
	return nil
}

func (p *TraceRemoteClient) CreateTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (tracesvc.EncodedTraceRequestID, error) {
	body := remotestore.CreateTraceRequestRequest{
		ConversationID:        conversationID,
		ConversationRequestID: string(conversationRequestID),
	}
	var info remotestore.TraceRequestInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "requests",
		Target: &info,
	}, body); err != nil {
		return "", fmt.Errorf("remote trace: create request: %w", err)
	}
	return tracesvc.EncodedTraceRequestID(info.ID), nil
}

func (p *TraceRemoteClient) SetRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error {
	body := remotestore.SetTraceRequestStatusRequest{
		ConversationRequestID: string(conversationRequestID),
		Status:                string(status),
	}
	if statusData != nil {
		statusDataJSON, err := serializable.AppendJSON(nil, statusData)
		if err != nil {
			return fmt.Errorf("remote trace: encode status data: %w", err)
		}
		body.StatusData = json.RawMessage(statusDataJSON)
	}
	if err := p.rsc.Post(ctx, requestInfo{Path: "requests/status"}, body); err != nil {
		return fmt.Errorf("remote trace: set request status: %w", err)
	}
	return nil
}

func (p *TraceRemoteClient) CreateRootHop(ctx context.Context, requestID tracesvc.EncodedTraceRequestID, linkID, actionID string) (tracesvc.EncodedTraceHopID, error) {
	body := remotestore.CreateRootHopRequest{
		TraceRequestID: string(requestID),
		LinkID:         linkID,
		ActionID:       actionID,
	}
	var info remotestore.TraceHopInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "hops/root",
		Target: &info,
	}, body); err != nil {
		return "", fmt.Errorf("remote trace: create root hop: %w", err)
	}
	return tracesvc.EncodedTraceHopID(info.ID), nil
}

func (p *TraceRemoteClient) CreateTraceHop(ctx context.Context, parentHopID tracesvc.EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID, actionID string) (tracesvc.EncodedTraceHopID, error) {
	body := remotestore.CreateTraceHopRequest{
		ParentHopID:           string(parentHopID),
		ConversationRequestID: string(conversationRequestID),
		LinkID:                linkID,
		ActionID:              actionID,
	}
	var info remotestore.TraceHopInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "hops",
		Target: &info,
	}, body); err != nil {
		return "", fmt.Errorf("remote trace: create hop: %w", err)
	}
	return tracesvc.EncodedTraceHopID(info.ID), nil
}

func (p *TraceRemoteClient) CreateTraceHopCheckpoint(ctx context.Context, hopID tracesvc.EncodedTraceHopID, checkpointID checkpoint.ID) error {
	body := remotestore.CreateTraceHopCheckpointRequest{
		HopID:        string(hopID),
		CheckpointID: string(checkpointID),
	}
	if err := p.rsc.Post(ctx, requestInfo{Path: "hop_checkpoints"}, body); err != nil {
		return fmt.Errorf("remote trace: create hop checkpoint: %w", err)
	}
	return nil
}

func (p *TraceRemoteClient) FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (tracesvc.EncodedTraceHopID, error) {
	q := make(url.Values)
	q.Set("checkpoint_id", string(checkpointID))
	var info remotestore.TraceHopCheckpointInfo
	err := p.rsc.Get(ctx, requestInfo{
		Path:   "hop_checkpoints",
		Query:  q,
		Target: &info,
	})
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		// No hop has this checkpoint. Return what the database provider
		// returns, so the caller treats it the same way.
		return "", sql.ErrNoRows
	}
	if err != nil {
		return "", fmt.Errorf("remote trace: find hop by checkpoint: %w", err)
	}
	return tracesvc.EncodedTraceHopID(info.HopID), nil
}

func (p *TraceRemoteClient) CreateTraceMessage(ctx context.Context, hopID tracesvc.EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (tracesvc.EncodedTraceMessageID, error) {
	partsJSON, err := serializable.AppendJSON(nil, parts)
	if err != nil {
		return "", fmt.Errorf("remote trace: encode message parts: %w", err)
	}
	body := remotestore.CreateTraceMessageRequest{
		HopID:        string(hopID),
		MessageRole:  string(role),
		MessageParts: json.RawMessage(partsJSON),
		IsError:      isError,
		ErrorMessage: errorMessage,
	}
	var info remotestore.TraceMessageInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "messages",
		Target: &info,
	}, body); err != nil {
		return "", fmt.Errorf("remote trace: create message: %w", err)
	}
	return tracesvc.EncodedTraceMessageID(info.ID), nil
}

func (p *TraceRemoteClient) CreateModelTrace(ctx context.Context, record *tracesvc.ModelTraceRecord) error {
	body := remotestore.CreateModelTraceRequest{
		TraceMessageID: string(record.TraceMessageID), ProviderType: record.ProviderType.Key(),
		TimeStart: record.TimeStart, TimeEnd: record.TimeEnd,
		TokensIn: record.TokensIn, TokensOut: record.TokensOut, ModelName: record.ModelName,
		Config: optionalRaw(record.Config), Usage: optionalRaw(record.Usage),
		TokensTotal: optionalPointer(record.TokensTotal), TokensUncachedIn: optionalPointer(record.TokensUncachedIn),
		TokensCacheRead: optionalPointer(record.TokensCacheRead), TokensCacheWrite: optionalPointer(record.TokensCacheWrite),
		TokensReasoning: optionalPointer(record.TokensReasoning), CostTotal: optionalPointer(record.CostTotal),
		Metadata: optionalRaw(record.Metadata), CostBreakdown: optionalRaw(record.CostBreakdown),
	}
	if err := p.rsc.Post(ctx, requestInfo{Path: "models"}, body); err != nil {
		return fmt.Errorf("remote trace: create model trace: %w", err)
	}
	return nil
}

func optionalPointer[T any](value optional.Optional[T]) *T {
	if !value.HasValue() {
		return nil
	}
	v := value.Value()
	return &v
}

func optionalRaw(o optional.Optional[json.RawMessage]) json.RawMessage {
	if !o.HasValue() {
		return nil
	}
	return o.Value()
}
