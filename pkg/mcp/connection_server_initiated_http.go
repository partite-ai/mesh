package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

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

func (c *serverInitiatedHTTPConnection) createSession(ctx context.Context) (ConnectionSession, error) {
	return &serverInitiatedHTTPSession{
		connection: c,
		// The client mints the session id for this transport: it is the key the
		// server tags messages with so they can be demultiplexed off the shared
		// event stream, not MCP's protocol-level session.
		sessionID: generateSessionID(),
		done:      make(chan struct{}),
	}, nil
}

// serverInitiatedHTTPSession drives the Server Initiated HTTP transport, where
// the MCP server connects outwards and requests are exchanged through a durable
// queue. Requests are built and results parsed with the SDK's types, but the
// dispatch is mesh's own because a reply may be delivered by another process.
type serverInitiatedHTTPSession struct {
	baseSession
	connection *serverInitiatedHTTPConnection
	sessionID  string
	done       chan struct{}
	closeOnce  sync.Once
}

var _ ConnectionSession = (*serverInitiatedHTTPSession)(nil)
var _ asyncSession = (*serverInitiatedHTTPSession)(nil)

func (s *serverInitiatedHTTPSession) start(ctx context.Context) error {
	// The server completed its own handshake when it connected, so the stored
	// runtime info stands in for one here.
	info, err := s.connection.runtimeInfoStore.GetConnectionRuntimeInfo(ctx, s.connection.id)
	if err != nil {
		return fmt.Errorf("failed to get connection runtime info: %w", err)
	}
	if info == nil {
		return fmt.Errorf("MCP server is not connected")
	}
	if info.Tools != nil {
		s.setTools(info.Tools)
	}

	readerCtx, cancel := context.WithCancel(context.Background())
	go func() {
		<-s.done
		cancel()
	}()
	go s.readInbound(readerCtx)

	return nil
}

// readInbound applies notifications the server sends for this session.
func (s *serverInitiatedHTTPSession) readInbound(ctx context.Context) {
	for {
		request, err := s.connection.requestStore.TakeInboundRequest(ctx, s.connection.id, s.sessionID)
		if err != nil {
			if ctx.Err() == nil {
				log.Error(ctx, "failed to take inbound request", "error", err)
			}
			return
		}

		message, err := sdkjsonrpc.DecodeMessage(request.Message)
		if err != nil {
			log.Error(ctx, "failed to decode inbound message", "error", err)
			continue
		}
		if call, ok := message.(*sdkjsonrpc.Request); ok && !call.ID.IsValid() {
			// A request without an id is a notification.
			if call.Method == notificationToolListChanged {
				s.resetTools()
			}
		}
	}
}

// alive reports whether the session is still usable. There is no peer connection
// to lose here: requests go through a durable queue, so the session is usable
// until it is destroyed.
func (s *serverInitiatedHTTPSession) alive() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *serverInitiatedHTTPSession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.getToolsVia(ctx, func(ctx context.Context) ([]*ToolDefinition, error) {
		// Reached only when the server did not include its tools when it
		// connected, or after it reported the list changed.
		result, err := sendQueuedRequest[sdk.ListToolsResult](ctx, s, "tools/list", &sdk.ListToolsParams{})
		if err != nil {
			return nil, fmt.Errorf("failed to list tools: %w", err)
		}

		var tools []*ToolDefinition
		for _, tool := range result.Tools {
			definition, err := toolDefinitionFromSDK(tool)
			if err != nil {
				return nil, err
			}
			if definition == nil {
				continue
			}
			tools = append(tools, definition)
		}
		return tools, nil
	})
}

func (s *serverInitiatedHTTPSession) callTool(ctx context.Context, params *sdk.CallToolParams) (*sdk.CallToolResult, error) {
	return sendQueuedRequest[sdk.CallToolResult](ctx, s, "tools/call", params)
}

func (s *serverInitiatedHTTPSession) callToolAsync(ctx context.Context, params *sdk.CallToolParams, responseCorrelationKey serializable.Value) error {
	requestID := generateRequestID()
	message, err := encodeQueuedRequest(requestID, "tools/call", params)
	if err != nil {
		return err
	}

	return s.connection.requestStore.CreateRequest(ctx, s.connection.id, requestID, responseCorrelationKey, &QueueRequest{
		SessionID: s.sessionID,
		Message:   message,
	})
}

func (s *serverInitiatedHTTPSession) destroy(ctx context.Context) error {
	s.closeOnce.Do(func() {
		close(s.done)
	})
	return s.connection.requestStore.CreateSessionTermination(ctx, s.connection.id, s.sessionID)
}

// sendQueuedRequest queues a request and waits for the server to answer it.
func sendQueuedRequest[T any](ctx context.Context, s *serverInitiatedHTTPSession, method string, params any) (*T, error) {
	requestID := generateRequestID()
	message, err := encodeQueuedRequest(requestID, method, params)
	if err != nil {
		return nil, err
	}

	err = s.connection.requestStore.CreateRequest(ctx, s.connection.id, requestID, nil, &QueueRequest{
		SessionID: s.sessionID,
		Message:   message,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	queued, err := s.connection.requestStore.AwaitResponse(ctx, s.connection.id, requestID)
	if err != nil {
		return nil, fmt.Errorf("failed to get response: %w", err)
	}

	response, err := decodeQueuedResponse(queued.Message)
	if err != nil {
		return nil, err
	}
	if got := response.ID.Raw(); got != requestID {
		return nil, fmt.Errorf("response ID mismatch: expected %s, got %v", requestID, got)
	}

	var result T
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal %s result: %w", method, err)
	}
	return &result, nil
}

// DecodeQueuedToolResult reads a tool result that a Server Initiated HTTP server
// placed on the queue. It is exported because the reply is delivered by whichever
// process picks it up, which is not the one that made the call.
func DecodeQueuedToolResult(message json.RawMessage) (*sdk.CallToolResult, error) {
	response, err := decodeQueuedResponse(message)
	if err != nil {
		return nil, err
	}

	var result sdk.CallToolResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal tool result: %w", err)
	}
	return &result, nil
}

// encodeQueuedRequest renders a JSON-RPC request for the queue.
func encodeQueuedRequest(requestID string, method string, params any) ([]byte, error) {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %s params: %w", method, err)
	}
	id, err := sdkjsonrpc.MakeID(requestID)
	if err != nil {
		return nil, fmt.Errorf("failed to build request id: %w", err)
	}
	message, err := sdkjsonrpc.EncodeMessage(&sdkjsonrpc.Request{
		ID:     id,
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode %s request: %w", method, err)
	}
	return message, nil
}

// decodeQueuedResponse reads a JSON-RPC response off the queue, turning a
// protocol error into a Go error.
func decodeQueuedResponse(data []byte) (*sdkjsonrpc.Response, error) {
	message, err := sdkjsonrpc.DecodeMessage(data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	response, ok := message.(*sdkjsonrpc.Response)
	if !ok {
		return nil, fmt.Errorf("expected a JSON-RPC response, got %T", message)
	}
	if response.Error != nil {
		return nil, response.Error
	}
	return response, nil
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		panic("failed to generate random bytes")
	}
	return hex.EncodeToString(b)
}
