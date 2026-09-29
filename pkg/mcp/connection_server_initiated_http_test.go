package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// fakeQueueStore is an in-memory stand-in for the durable request queue the
// Server Initiated HTTP transport exchanges messages through.
type fakeQueueStore struct {
	mu sync.Mutex

	// outbound records what was queued for the server, in order.
	outbound []queuedCall
	// terminations records session ids that were torn down.
	terminations []string
	// notifications records notifications queued for the server.
	notifications []*QueueRequest

	// reply, when set, answers the next request with this result JSON.
	reply string
	// replyError, when set, answers the next request with this JSON-RPC error.
	replyError string

	// inbound delivers server-initiated messages to the session.
	inbound chan *QueueRequest
}

type queuedCall struct {
	requestID      string
	correlationKey serializable.Value
	request        *QueueRequest
}

func newFakeQueueStore() *fakeQueueStore {
	return &fakeQueueStore{inbound: make(chan *QueueRequest, 4)}
}

func (s *fakeQueueStore) CreateRequest(_ context.Context, _, requestID string, key serializable.Value, message *QueueRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outbound = append(s.outbound, queuedCall{requestID: requestID, correlationKey: key, request: message})
	return nil
}

func (s *fakeQueueStore) CreateNotification(_ context.Context, _ string, message *QueueRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifications = append(s.notifications, message)
	return nil
}

func (s *fakeQueueStore) CreateSessionTermination(_ context.Context, _, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminations = append(s.terminations, sessionID)
	return nil
}

func (s *fakeQueueStore) TakeOutboundRequest(context.Context, string, optional.Optional[time.Duration]) (string, *QueueRequest, error) {
	return "", nil, fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) ExtendOutboundRequestLease(context.Context, string, string, optional.Optional[time.Duration]) error {
	return nil
}

func (s *fakeQueueStore) AddInboundResponse(context.Context, string, string, *QueueRequest) error {
	return nil
}

func (s *fakeQueueStore) AddInboundRequest(context.Context, string, *QueueRequest) error {
	return nil
}

func (s *fakeQueueStore) TakeInboundRequest(ctx context.Context, _, _ string) (*QueueRequest, error) {
	select {
	case request := <-s.inbound:
		return request, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// AwaitResponse answers the queued request the way the remote server would.
func (s *fakeQueueStore) AwaitResponse(_ context.Context, _, requestID string) (*QueueRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	body := s.reply
	if s.replyError != "" {
		return &QueueRequest{Message: json.RawMessage(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"error":%s}`, requestID, s.replyError))}, nil
	}
	return &QueueRequest{Message: json.RawMessage(
		fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"result":%s}`, requestID, body))}, nil
}

func (s *fakeQueueStore) TakeAsyncResponse(context.Context) (*QueueRequest, serializable.Value, func(), error) {
	return nil, nil, nil, fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) queued() []queuedCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]queuedCall(nil), s.outbound...)
}

func (s *fakeQueueStore) terminated() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.terminations...)
}

type fakeRuntimeInfoStore struct {
	info *SIHConnectionRuntimeInfo
}

func (s *fakeRuntimeInfoStore) GetConnectionRuntimeInfo(context.Context, string) (*SIHConnectionRuntimeInfo, error) {
	return s.info, nil
}

func (s *fakeRuntimeInfoStore) AddConnectionRuntimeInfo(context.Context, string, *SIHConnectionRuntimeInfo) (func(), error) {
	return func() {}, nil
}

func newSIHSession(t *testing.T, store *fakeQueueStore, info *SIHConnectionRuntimeInfo) ConnectionSession {
	t.Helper()

	connection := NewServerInitiatedHTTPConnection("conn-1", store, &fakeRuntimeInfoStore{info: info})
	session, err := connection.createSession(context.Background())
	if err != nil {
		t.Fatalf("createSession: %v", err)
	}
	if err := session.start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = session.destroy(context.Background()) })
	return session
}

// The server completes its own handshake before connecting, so the tools it
// reported then are used without a round trip through the queue.
func TestSIHUsesToolsReportedAtConnectTime(t *testing.T) {
	store := newFakeQueueStore()
	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{
		ProtocolVersion: "2025-11-25",
		Tools:           []*ToolDefinition{{Name: "echo"}},
	})

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools = %+v", tools)
	}
	if got := store.queued(); len(got) != 0 {
		t.Errorf("queued %d requests, want none when the server already reported its tools", len(got))
	}
}

// When the server did not include its tools, they are fetched over the queue.
func TestSIHFallsBackToQueuedToolsList(t *testing.T) {
	store := newFakeQueueStore()
	store.reply = `{"tools":[{"name":"search","description":"find things","inputSchema":{"type":"object"}}]}`

	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{ProtocolVersion: "2025-11-25"})

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "search" {
		t.Fatalf("tools = %+v", tools)
	}

	queued := store.queued()
	if len(queued) != 1 {
		t.Fatalf("queued %d requests, want 1", len(queued))
	}
	if method := queuedMethod(t, queued[0].request); method != "tools/list" {
		t.Errorf("queued method = %q, want tools/list", method)
	}
}

func TestSIHCallToolQueuesAndDecodesTypedContent(t *testing.T) {
	store := newFakeQueueStore()
	store.reply = `{"content":[{"type":"text","text":"done"}],"structuredContent":{"ok":true}}`

	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{ProtocolVersion: "2025-11-25"})

	result, err := session.callTool(context.Background(), &sdk.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hi"},
		Meta:      sdk.Meta{"com.partite/conversation": "conv-1"},
	})
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("content = %+v", result.Content)
	}
	text, ok := result.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content is %T, want text", result.Content[0])
	}
	if text.Text != "done" {
		t.Errorf("text = %q", text.Text)
	}
	if result.StructuredContent == nil {
		t.Error("structured content was dropped")
	}

	queued := store.queued()
	if len(queued) != 1 {
		t.Fatalf("queued %d requests, want 1", len(queued))
	}
	if method := queuedMethod(t, queued[0].request); method != "tools/call" {
		t.Errorf("queued method = %q, want tools/call", method)
	}
	// The session id is how the server tags the reply for demultiplexing.
	if queued[0].request.SessionID == "" {
		t.Error("queued request carries no session id")
	}
	// Conversation metadata has to survive the trip through the queue.
	if body := string(queued[0].request.Message); !strings.Contains(body, "com.partite/conversation") {
		t.Errorf("queued request lost its _meta: %s", body)
	}
}

// A protocol error from the server must surface as an error, not an empty result.
func TestSIHCallToolSurfacesProtocolErrors(t *testing.T) {
	store := newFakeQueueStore()
	store.replyError = `{"code":-32602,"message":"Unknown tool: nope"}`

	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{ProtocolVersion: "2025-11-25"})

	_, err := session.callTool(context.Background(), &sdk.CallToolParams{Name: "nope"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "Unknown tool") {
		t.Errorf("error does not carry the server's message: %v", err)
	}
}

// The async path hands the call off with a correlation key and does not wait.
func TestSIHCallToolAsyncQueuesWithCorrelationKey(t *testing.T) {
	store := newFakeQueueStore()
	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{ProtocolVersion: "2025-11-25"})

	async, ok := session.(asyncSession)
	if !ok {
		t.Fatalf("session %T does not support async delivery", session)
	}

	key := serializable.NewMap(serializable.ObjectProperty{
		Key:   "conversation_id",
		Value: serializable.VString("conv-1"),
	})
	if err := async.callToolAsync(context.Background(), &sdk.CallToolParams{Name: "echo"}, key); err != nil {
		t.Fatalf("callToolAsync: %v", err)
	}

	queued := store.queued()
	if len(queued) != 1 {
		t.Fatalf("queued %d requests, want 1", len(queued))
	}
	if queued[0].correlationKey == nil {
		t.Error("queued request carries no correlation key, so the reply cannot be routed back")
	}
	if queued[0].requestID == "" {
		t.Error("queued request has no id to correlate the reply with")
	}
}

// A tools/list_changed notification from the server drops the cached list.
func TestSIHNotificationInvalidatesToolCache(t *testing.T) {
	store := newFakeQueueStore()
	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{
		ProtocolVersion: "2025-11-25",
		Tools:           []*ToolDefinition{{Name: "echo"}},
	})

	store.inbound <- &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`)}

	base := &session.(*serverInitiatedHTTPSession).baseSession
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		base.mu.Lock()
		invalidated := base.tools == nil
		base.mu.Unlock()
		if invalidated {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("tools/list_changed did not invalidate the cached tool list")
}

func TestSIHDestroyTerminatesTheServerSession(t *testing.T) {
	store := newFakeQueueStore()
	session := newSIHSession(t, store, &SIHConnectionRuntimeInfo{ProtocolVersion: "2025-11-25"})

	if err := session.destroy(context.Background()); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if got := store.terminated(); len(got) != 1 {
		t.Errorf("terminated %d sessions, want 1", len(got))
	}

	// destroy runs again from the test cleanup, and must not panic.
	if err := session.destroy(context.Background()); err != nil {
		t.Fatalf("second destroy: %v", err)
	}
}

// An unconnected server has no runtime info, which has to be reported rather
// than producing a session that cannot work.
func TestSIHStartFailsWhenServerIsNotConnected(t *testing.T) {
	connection := NewServerInitiatedHTTPConnection("conn-1", newFakeQueueStore(), &fakeRuntimeInfoStore{})
	session, err := connection.createSession(context.Background())
	if err != nil {
		t.Fatalf("createSession: %v", err)
	}
	if err := session.start(context.Background()); err == nil {
		t.Fatal("expected start to fail when the server is not connected")
	}
}

// The reply is decoded by whichever process picks it up, so the exported
// decoder has to handle the full range of content.
func TestDecodeQueuedToolResult(t *testing.T) {
	result, err := DecodeQueuedToolResult(json.RawMessage(`{"jsonrpc":"2.0","id":"r1","result":{
		"content":[
			{"type":"text","text":"hello"},
			{"type":"resource","resource":{"uri":"x://1","mimeType":"application/x-partite-artifact","text":"{}"}}
		]}}`))
	if err != nil {
		t.Fatalf("DecodeQueuedToolResult: %v", err)
	}
	if len(result.Content) != 2 {
		t.Fatalf("content = %+v", result.Content)
	}
	embedded, ok := result.Content[1].(*sdk.EmbeddedResource)
	if !ok {
		t.Fatalf("second block is %T, want an embedded resource", result.Content[1])
	}
	if embedded.Resource.MIMEType != artifactMimeType {
		t.Errorf("artifact mime type lost: %q", embedded.Resource.MIMEType)
	}
}

func queuedMethod(t *testing.T, request *QueueRequest) string {
	t.Helper()
	message, err := sdkjsonrpc.DecodeMessage(request.Message)
	if err != nil {
		t.Fatalf("decode queued message: %v", err)
	}
	call, ok := message.(*sdkjsonrpc.Request)
	if !ok {
		t.Fatalf("queued message is %T, want a request", message)
	}
	return call.Method
}
