package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	tracesvc "github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

// TraceRemoteClient is the HTTP implementation of trace.TraceRemote. Each
// method emits one request to the cloud's /remotestore/trace/* endpoints.
// The trace package wraps this in a remoteTraceProvider (via
// trace.NewRemoteProvider) so the rest of pkg/trace stays HTTP-agnostic.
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

func (p *TraceRemoteClient) StartTrace(ctx context.Context, conversationID string, meshVersionID string) (*trace.Trace, error) {
	body := remotestore.StartTraceRequest{
		ConversationID: conversationID,
		MeshVersionID:  meshVersionID,
	}
	var info remotestore.TraceInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "start",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: start trace: %w", err)
	}
	return decodeTraceInfo(&info)
}

func (p *TraceRemoteClient) GetTrace(ctx context.Context, conversationID string) (*trace.Trace, error) {
	q := make(url.Values)
	q.Set("conversation_id", conversationID)
	var info remotestore.TraceInfo
	if err := p.rsc.Get(ctx, requestInfo{
		Path:   "",
		Query:  q,
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("remote trace: get trace: %w", err)
	}
	return decodeTraceInfo(&info)
}

func (p *TraceRemoteClient) CreateTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (*trace.TraceRequest, error) {
	body := remotestore.CreateTraceRequestRequest{
		ConversationID:        conversationID,
		ConversationRequestID: string(conversationRequestID),
	}
	var info remotestore.TraceRequestInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "requests",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: create request: %w", err)
	}
	return decodeTraceRequestInfo(&info)
}

func (p *TraceRemoteClient) CreateRootHop(ctx context.Context, requestID trace.TraceRequestID, linkID, actionID string) (*trace.TraceHop, error) {
	body := remotestore.CreateRootHopRequest{
		TraceRequestID: requestID.ExternalRepresentation(),
		LinkID:         linkID,
		ActionID:       actionID,
	}
	var info remotestore.TraceHopInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "hops/root",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: create root hop: %w", err)
	}
	return decodeTraceHopInfo(&info)
}

func (p *TraceRemoteClient) CreateTraceHop(ctx context.Context, parentHopID trace.TraceHopID, conversationRequestID convoruntime.RequestID, linkID, actionID string) (*trace.TraceHop, error) {
	body := remotestore.CreateTraceHopRequest{
		ParentHopID:           parentHopID.ExternalRepresentation(),
		ConversationRequestID: string(conversationRequestID),
		LinkID:                linkID,
		ActionID:              actionID,
	}
	var info remotestore.TraceHopInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "hops",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: create hop: %w", err)
	}
	return decodeTraceHopInfo(&info)
}

func (p *TraceRemoteClient) CreateTraceHopCheckpoint(ctx context.Context, hopID trace.TraceHopID, checkpointID checkpoint.ID) (*trace.TraceHopCheckpoint, error) {
	body := remotestore.CreateTraceHopCheckpointRequest{
		HopID:        hopID.ExternalRepresentation(),
		CheckpointID: string(checkpointID),
	}
	var info remotestore.TraceHopCheckpointInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "hop_checkpoints",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: create hop checkpoint: %w", err)
	}
	return decodeTraceHopCheckpointInfo(&info)
}

func (p *TraceRemoteClient) FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (*trace.TraceHopCheckpoint, error) {
	q := make(url.Values)
	q.Set("checkpoint_id", string(checkpointID))
	var info remotestore.TraceHopCheckpointInfo
	if err := p.rsc.Get(ctx, requestInfo{
		Path:   "hop_checkpoints",
		Query:  q,
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("remote trace: find hop by checkpoint: %w", err)
	}
	return decodeTraceHopCheckpointInfo(&info)
}

func (p *TraceRemoteClient) CreateTraceMessage(ctx context.Context, hopID trace.TraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (*trace.TraceMessage, error) {
	partsJSON, err := serializable.AppendJSON(nil, parts)
	if err != nil {
		return nil, fmt.Errorf("remote trace: encode message parts: %w", err)
	}
	body := remotestore.CreateTraceMessageRequest{
		HopID:        hopID.ExternalRepresentation(),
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
		return nil, fmt.Errorf("remote trace: create message: %w", err)
	}
	return decodeTraceMessageInfo(&info)
}

func (p *TraceRemoteClient) CreateModelTrace(ctx context.Context, providerType configuration.ModelProviderType, traceMessageID trace.TraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) (*trace.TraceModel, error) {
	body := remotestore.CreateModelTraceRequest{
		TraceMessageID: traceMessageID.ExternalRepresentation(),
		ProviderType:   providerType.Key(),
		TimeStart:      timeStart,
		TimeEnd:        timeEnd,
		TokensIn:       tokensIn,
		TokensOut:      tokensOut,
		ModelName:      modelName,
		Config:         optionalRaw(config),
		Usage:          optionalRaw(usage),
	}
	var info remotestore.TraceModelInfo
	if err := p.rsc.Post(ctx, requestInfo{
		Path:   "models",
		Target: &info,
	}, body); err != nil {
		return nil, fmt.Errorf("remote trace: create model trace: %w", err)
	}
	return decodeTraceModelInfo(&info)
}

func optionalRaw(o optional.Optional[json.RawMessage]) json.RawMessage {
	if !o.HasValue() {
		return nil
	}
	return o.Value()
}

// --- decoders ---------------------------------------------------------------

func decodeTraceInfo(info *remotestore.TraceInfo) (*trace.Trace, error) {
	id, err := common.ParseID[trace.Trace](info.ID)
	if err != nil {
		return nil, fmt.Errorf("parse trace id: %w", err)
	}
	snapID, err := common.ParseID[trace.TraceSnapshot](info.SnapshotID)
	if err != nil {
		return nil, fmt.Errorf("parse snapshot id: %w", err)
	}
	return &trace.Trace{
		ID:             id,
		ConversationID: info.ConversationID,
		SnapshotID:     snapID,
		CreatedAt:      info.CreatedAt,
	}, nil
}

func decodeTraceRequestInfo(info *remotestore.TraceRequestInfo) (*trace.TraceRequest, error) {
	id, err := common.ParseID[trace.TraceRequest](info.ID)
	if err != nil {
		return nil, fmt.Errorf("parse trace request id: %w", err)
	}
	traceID, err := common.ParseID[trace.Trace](info.TraceID)
	if err != nil {
		return nil, fmt.Errorf("parse trace id: %w", err)
	}
	return &trace.TraceRequest{
		ID:                    id,
		TraceID:               traceID,
		ConversationRequestID: convoruntime.RequestID(info.ConversationRequestID),
		CreatedAt:             info.CreatedAt,
	}, nil
}

func decodeTraceHopInfo(info *remotestore.TraceHopInfo) (*trace.TraceHop, error) {
	id, err := common.ParseID[trace.TraceHop](info.ID)
	if err != nil {
		return nil, fmt.Errorf("parse hop id: %w", err)
	}
	requestID, err := common.ParseID[trace.TraceRequest](info.TraceRequestID)
	if err != nil {
		return nil, fmt.Errorf("parse trace request id: %w", err)
	}
	parent := optional.Nil[trace.TraceHopID]()
	if info.ParentID != "" {
		parentID, err := common.ParseID[trace.TraceHop](info.ParentID)
		if err != nil {
			return nil, fmt.Errorf("parse parent hop id: %w", err)
		}
		parent = optional.Of(parentID)
	}
	return &trace.TraceHop{
		ID:             id,
		ParentID:       parent,
		TraceRequestID: requestID,
		LinkID:         info.LinkID,
		ActionID:       info.ActionID,
		CreatedAt:      info.CreatedAt,
	}, nil
}

func decodeTraceHopCheckpointInfo(info *remotestore.TraceHopCheckpointInfo) (*trace.TraceHopCheckpoint, error) {
	hopID, err := common.ParseID[trace.TraceHop](info.HopID)
	if err != nil {
		return nil, fmt.Errorf("parse hop id: %w", err)
	}
	return &trace.TraceHopCheckpoint{
		HopID:        hopID,
		CheckpointID: checkpoint.ID(info.CheckpointID),
		CreatedAt:    info.CreatedAt,
	}, nil
}

func decodeTraceMessageInfo(info *remotestore.TraceMessageInfo) (*trace.TraceMessage, error) {
	id, err := common.ParseID[trace.TraceMessage](info.ID)
	if err != nil {
		return nil, fmt.Errorf("parse message id: %w", err)
	}
	hopID, err := common.ParseID[trace.TraceHop](info.HopID)
	if err != nil {
		return nil, fmt.Errorf("parse hop id: %w", err)
	}
	parts, err := serializable.ReadJSON(bytes.NewReader(info.MessageParts))
	if err != nil {
		return nil, fmt.Errorf("decode message parts: %w", err)
	}
	return &trace.TraceMessage{
		ID:           id,
		HopID:        hopID,
		MessageRole:  trace.TraceRole(info.MessageRole),
		MessageParts: parts,
		IsError:      info.IsError,
		ErrorMessage: info.ErrorMessage,
		CreatedAt:    info.CreatedAt,
	}, nil
}

func decodeTraceModelInfo(info *remotestore.TraceModelInfo) (*trace.TraceModel, error) {
	id, err := common.ParseID[trace.TraceModel](info.ID)
	if err != nil {
		return nil, fmt.Errorf("parse model trace id: %w", err)
	}
	msgID, err := common.ParseID[trace.TraceMessage](info.TraceMessageID)
	if err != nil {
		return nil, fmt.Errorf("parse trace message id: %w", err)
	}
	var config optional.Optional[json.RawMessage]
	if len(info.Config) > 0 {
		config = optional.Of(info.Config)
	}
	var usage optional.Optional[json.RawMessage]
	if len(info.Usage) > 0 {
		usage = optional.Of(info.Usage)
	}
	// The cloud echoes the provider type this mesh sent. An unknown key
	// keeps the zero value, as before; the create call already succeeded.
	providerType, _ := model.ParseProviderType(info.ProviderType)
	return &trace.TraceModel{
		ID:             id,
		TraceMessageID: msgID,
		ProviderType:   providerType,
		TimeStart:      info.TimeStart,
		TimeEnd:        info.TimeEnd,
		TokensIn:       info.TokensIn,
		TokensOut:      info.TokensOut,
		ModelName:      info.ModelName,
		Config:         config,
		Usage:          usage,
	}, nil
}
