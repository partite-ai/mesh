package trace

import (
	"context"
	"encoding/json"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// TraceRemote is the transport-shaped trace surface — the seam between
// pkg/trace and any wire transport that wants to ferry trace operations
// across a boundary. Its methods are exported so packages outside
// pkg/trace can implement it (most notably the HTTP client in
// pkg/remotestore/runtime).
//
// The mesh side uses TraceRemote in two directions:
//
//   - As a client: pkg/remotestore/runtime implements TraceRemote by
//     calling HTTP endpoints on the cloud; remoteTraceProvider wraps such
//     an implementation to satisfy the (unexported-method) Provider
//     interface this package uses internally.
//   - As a server-side adapter: the cloud constructs a TraceRemote via
//     NewDBTraceRemote that routes each incoming HTTP request straight
//     into a local dbTraceProvider. The cloud's trace HTTP API decodes
//     wire requests and calls these methods.
//
// Keeping Provider unexported and TraceRemote exported means the trace
// runtime contract never leaks out of pkg/trace, while transport authors
// have a clean, stable interface to target.
type TraceRemote interface {
	StartTrace(ctx context.Context, conversationID string, meshVersionID string) error
	CreateTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error)
	SetRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error
	CreateRootHop(ctx context.Context, requestID EncodedTraceRequestID, linkID string, actionID string) (EncodedTraceHopID, error)
	CreateTraceHop(ctx context.Context, parentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (EncodedTraceHopID, error)
	CreateTraceHopCheckpoint(ctx context.Context, hopID EncodedTraceHopID, checkpointID checkpoint.ID) error
	FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (EncodedTraceHopID, error)
	CreateTraceMessage(ctx context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error)
	CreateModelTrace(ctx context.Context, providerType configuration.ModelProviderType, traceMessageID EncodedTraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) error
}

// NewRemoteProvider returns a Provider whose method bodies delegate to a
// TraceRemote. The mesh constructs one in cloud mode with the HTTP-based
// TraceRemote from pkg/remotestore/runtime.
func NewRemoteProvider(remote TraceRemote) Provider {
	return &remoteTraceProvider{remote: remote}
}

// remoteTraceProvider satisfies Provider by forwarding to a TraceRemote.
// It does no encoding work itself — the TraceRemote implementation owns
// the wire format.
type remoteTraceProvider struct {
	remote TraceRemote
}

var _ Provider = (*remoteTraceProvider)(nil)

func (p *remoteTraceProvider) startTrace(ctx context.Context, conversationID string, meshVersionID string) error {
	return p.remote.StartTrace(ctx, conversationID, meshVersionID)
}

func (p *remoteTraceProvider) createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error) {
	return p.remote.CreateTraceRequest(ctx, conversationID, conversationRequestID)
}

func (p *remoteTraceProvider) setRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error {
	return p.remote.SetRequestStatus(ctx, conversationRequestID, status, statusData)
}

func (p *remoteTraceProvider) createRootHop(ctx context.Context, requestID EncodedTraceRequestID, linkID, actionID string) (EncodedTraceHopID, error) {
	return p.remote.CreateRootHop(ctx, requestID, linkID, actionID)
}

func (p *remoteTraceProvider) createTraceHop(ctx context.Context, parentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID, actionID string) (EncodedTraceHopID, error) {
	return p.remote.CreateTraceHop(ctx, parentHopID, conversationRequestID, linkID, actionID)
}

func (p *remoteTraceProvider) createTraceHopCheckpoint(ctx context.Context, hopID EncodedTraceHopID, checkpointID checkpoint.ID) error {
	return p.remote.CreateTraceHopCheckpoint(ctx, hopID, checkpointID)
}

func (p *remoteTraceProvider) findHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (EncodedTraceHopID, error) {
	return p.remote.FindHopByCheckpoint(ctx, checkpointID)
}

func (p *remoteTraceProvider) createTraceMessage(ctx context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	return p.remote.CreateTraceMessage(ctx, hopID, role, parts, isError, errorMessage)
}

func (p *remoteTraceProvider) createModelTrace(ctx context.Context, providerType configuration.ModelProviderType, traceMessageID EncodedTraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) error {
	return p.remote.CreateModelTrace(ctx, providerType, traceMessageID, timeStart, timeEnd, tokensIn, tokensOut, modelName, config, usage)
}

// NewDBTraceRemote returns a TraceRemote that routes each call straight
// into a dbTraceProvider over the given database. It is the cloud-side
// adapter: the trace HTTP server decodes incoming wire requests and
// invokes these methods, which then call the (unexported) Provider
// methods on the in-process dbTraceProvider.
func NewDBTraceRemote(db *tx.DB) TraceRemote {
	return &dbTraceRemote{p: newDBProvider(db)}
}

type dbTraceRemote struct {
	p *dbTraceProvider
}

var _ TraceRemote = (*dbTraceRemote)(nil)

func (r *dbTraceRemote) StartTrace(ctx context.Context, conversationID string, meshVersionID string) error {
	return r.p.startTrace(ctx, conversationID, meshVersionID)
}

func (r *dbTraceRemote) CreateTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error) {
	return r.p.createTraceRequest(ctx, conversationID, conversationRequestID)
}

func (r *dbTraceRemote) SetRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error {
	return r.p.setRequestStatus(ctx, conversationRequestID, status, statusData)
}

func (r *dbTraceRemote) CreateRootHop(ctx context.Context, requestID EncodedTraceRequestID, linkID, actionID string) (EncodedTraceHopID, error) {
	return r.p.createRootHop(ctx, requestID, linkID, actionID)
}

func (r *dbTraceRemote) CreateTraceHop(ctx context.Context, parentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID, actionID string) (EncodedTraceHopID, error) {
	return r.p.createTraceHop(ctx, parentHopID, conversationRequestID, linkID, actionID)
}

func (r *dbTraceRemote) CreateTraceHopCheckpoint(ctx context.Context, hopID EncodedTraceHopID, checkpointID checkpoint.ID) error {
	return r.p.createTraceHopCheckpoint(ctx, hopID, checkpointID)
}

func (r *dbTraceRemote) FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (EncodedTraceHopID, error) {
	return r.p.findHopByCheckpoint(ctx, checkpointID)
}

func (r *dbTraceRemote) CreateTraceMessage(ctx context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	return r.p.createTraceMessage(ctx, hopID, role, parts, isError, errorMessage)
}

func (r *dbTraceRemote) CreateModelTrace(ctx context.Context, providerType configuration.ModelProviderType, traceMessageID EncodedTraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) error {
	return r.p.createModelTrace(ctx, providerType, traceMessageID, timeStart, timeEnd, tokensIn, tokensOut, modelName, config, usage)
}
