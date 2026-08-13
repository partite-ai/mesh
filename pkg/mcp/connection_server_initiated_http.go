package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type QueueRequestStore interface {
	CreateRequest(ctx context.Context, connectionID, requestID string, responseCorrelationKey serializable.Value, message *QueueRequest) error
	CreateNotification(ctx context.Context, connectionID string, message *QueueRequest) error
	CreateSessionTermination(ctx context.Context, connectionID, sessionID string) error
	TakeOutboundRequest(ctx context.Context, connectionID string, leaseTime optional.Optional[time.Duration]) (string, *QueueRequest, error)
	ExtendOutboundRequestLease(ctx context.Context, connectionID, requestID string, leaseTime optional.Optional[time.Duration]) error
	AddInboundResponse(ctx context.Context, connectionID, requestID string, content *QueueRequest) error
	AddInboundRequest(ctx context.Context, connectionID string, content *QueueRequest) error
	TakeInboundRequest(ctx context.Context, connectionID, sessionID string) (*QueueRequest, error)
	AwaitResponse(ctx context.Context, connectionID, requestID string) (*QueueRequest, error)
	TakeAsyncResponse(ctx context.Context) (*QueueRequest, serializable.Value, func(), error)
}

type SIHConnectionRuntimeInfoStore interface {
	GetConnectionRuntimeInfo(ctx context.Context, connectionID string) (*SIHConnectionRuntimeInfo, error)
	AddConnectionRuntimeInfo(ctx context.Context, connectionID string, info *SIHConnectionRuntimeInfo) (func(), error)
}

type SIHConnectionRuntimeInfo struct {
	ProtocolVersion string
	Tools           []*ToolDefinition
}

type QueueRequest struct {
	SessionID string
	Message   json.RawMessage
}

type serverInitiatedHTTPConnection struct {
	id               string
	requestStore     QueueRequestStore
	runtimeInfoStore SIHConnectionRuntimeInfoStore
}

func NewServerInitiatedHTTPConnection(id string, requestStore QueueRequestStore, runtimeInfoStore SIHConnectionRuntimeInfoStore) *serverInitiatedHTTPConnection {
	return &serverInitiatedHTTPConnection{
		id:               id,
		requestStore:     requestStore,
		runtimeInfoStore: runtimeInfoStore,
	}
}

func (c *serverInitiatedHTTPConnection) ID() string {
	return c.id
}

func (c *serverInitiatedHTTPConnection) ResumeSession(ctx context.Context, state *SessionState, cacheHooks SessionCacheHooks) StatefulSession {
	return &serverInitiatedHTTPSession{
		baseSession: baseSession{
			cacheHooks:   cacheHooks,
			sessionState: *state,
		},
		connection: c,
	}
}

func (c *serverInitiatedHTTPConnection) createSession(ctx context.Context) (ConnectionSession, error) {
	session := &serverInitiatedHTTPSession{
		connection: c,
		baseSession: baseSession{
			sessionState: SessionState{
				SessionID: generateSessionID(),
			},
		},
	}
	return session, nil
}

type serverInitiatedHTTPSession struct {
	baseSession
	connection *serverInitiatedHTTPConnection
	done       chan struct{}
}

var _ ConnectionSession = (*serverInitiatedHTTPSession)(nil)
var _ StatefulSession = (*serverInitiatedHTTPSession)(nil)

func (s *serverInitiatedHTTPSession) start(ctx context.Context) error {
	s.done = make(chan struct{})

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		<-s.done
		cancel()
	}()

	go func() {
		for {
			req, err := s.connection.requestStore.TakeInboundRequest(ctx, s.connection.id, s.sessionState.SessionID)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Error(ctx, "failed to take inbound request", "error", err)
				return
			}

			var reqMessage jsonRPCMessage
			err = json.Unmarshal(req.Message, &reqMessage)
			if err != nil {
				log.Error(ctx, "failed to unmarshal request message", "error", err)
			}

			switch reqMessage.Method {
			case "notifications/tools/list_changed":
				s.resetTools()
			}
		}
	}()
	return nil
}

func (s *serverInitiatedHTTPSession) isValid() bool {
	return true
}

func (s *serverInitiatedHTTPSession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.baseSession.getTools(ctx, s.sendRequest)
}

func (s *serverInitiatedHTTPSession) sendRequest(ctx context.Context, req *jsonRPCRequest) (*JSONRPCResponse, error) {
	if req.Method == "initialize" {
		ri, err := s.connection.runtimeInfoStore.GetConnectionRuntimeInfo(ctx, s.connection.id)
		if err != nil {
			return nil, fmt.Errorf("failed to get connection runtime info: %w", err)
		}

		s.baseSession.mu.Lock()
		s.baseSession.sessionState.Tools = ri.Tools
		s.baseSession.mu.Unlock()

		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  json.RawMessage(fmt.Sprintf(`{"protocolVersion": "%s", "capabilities": {"tools": {}}}`, ri.ProtocolVersion)),
		}, nil
	}

	sr, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}
	err = s.connection.requestStore.CreateRequest(ctx, s.connection.id, req.ID, nil, &QueueRequest{
		SessionID: s.sessionState.SessionID,
		Message:   sr,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := s.connection.requestStore.AwaitResponse(ctx, s.connection.id, req.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to get response: %w", err)
	}

	var responseMessage JSONRPCResponse
	err = json.Unmarshal(resp.Message, &responseMessage)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	if responseMessage.ID != req.ID {
		return nil, fmt.Errorf("response ID mismatch: expected %s, got %s", req.ID, responseMessage.ID)
	}

	return &responseMessage, nil
}

func (s *serverInitiatedHTTPSession) sendRequestAsync(ctx context.Context, req *jsonRPCRequest, responseCorrelationKey serializable.Value) error {
	sr, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}
	err = s.connection.requestStore.CreateRequest(ctx, s.connection.id, req.ID, responseCorrelationKey, &QueueRequest{
		SessionID: s.sessionState.SessionID,
		Message:   sr,
	})
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	return nil
}

func (s *serverInitiatedHTTPSession) sendNotification(ctx context.Context, notif *jsonRPCNotification) error {
	sr, err := json.Marshal(notif)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}
	err = s.connection.requestStore.CreateNotification(ctx, s.connection.id, &QueueRequest{
		SessionID: s.sessionState.SessionID,
		Message:   sr,
	})
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	return nil
}

func (s *serverInitiatedHTTPSession) destroy(ctx context.Context) error {
	close(s.done)
	s.baseSession.onDestroy(ctx)
	return s.connection.requestStore.CreateSessionTermination(ctx, s.connection.id, s.sessionState.SessionID)
}

func (s *serverInitiatedHTTPSession) Terminate(ctx context.Context) error {
	return s.destroy(ctx)
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		panic("failed to generate random bytes")
	}
	return hex.EncodeToString(b)
}
