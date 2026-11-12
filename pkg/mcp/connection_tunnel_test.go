package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// fakeQueueStore is an in-memory stand-in for the durable request queue the
// tunnel transport exchanges messages through.
type fakeQueueStore struct {
	mu sync.Mutex

	// outbound records what was queued for the server, in order.
	outbound []queuedCall
	// notifications records notifications queued for the server.
	notifications []*QueueRequest

	// reply, when set, answers the next request with this result JSON.
	reply string
	// replyError, when set, answers the next request with this JSON-RPC error.
	replyError string
}

type queuedCall struct {
	requestID      string
	correlationKey serializable.Value
	request        *QueueRequest
}

func newFakeQueueStore() *fakeQueueStore {
	return &fakeQueueStore{}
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

func (s *fakeQueueStore) FindStalledRequests(context.Context, time.Time, string) ([]*StalledRequest, error) {
	return nil, nil
}

func (s *fakeQueueStore) FailRequest(context.Context, string, *QueueRequest) error { return nil }

func (s *fakeQueueStore) TakeOutboundRequest(context.Context, string, *Subscription, []string, []string, optional.Optional[time.Duration]) (*DeliveredRequest, error) {
	return nil, fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) CompleteRequest(context.Context, string, *QueueRequest) error { return nil }

func (s *fakeQueueStore) ExtendRequestLease(context.Context, string, optional.Optional[time.Duration]) error {
	return nil
}

func (s *fakeQueueStore) ReleaseRequest(context.Context, string) error { return nil }

// SendSynchronousRequest queues the request and answers it the way the remote server
// would.
func (s *fakeQueueStore) SendSynchronousRequest(ctx context.Context, connectionID, requestID string, message *QueueRequest) (*QueueRequest, error) {
	if err := s.CreateRequest(ctx, connectionID, requestID, nil, message); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.replyError != "" {
		return &QueueRequest{Message: json.RawMessage(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"error":%s}`, requestID, s.replyError))}, nil
	}
	return &QueueRequest{Message: json.RawMessage(
		fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"result":%s}`, requestID, s.reply))}, nil
}

func (s *fakeQueueStore) ClaimAsyncResponse(context.Context, time.Time) (*AsyncResponse, bool, error) {
	return nil, false, fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) RetryAsyncResponse(context.Context, string, time.Time) error {
	return fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) NextAsyncResponseRetry(context.Context) (time.Time, bool, error) {
	return time.Time{}, false, fmt.Errorf("not used by these tests")
}

func (s *fakeQueueStore) WatchAsyncResponses() ResponseWatcher {
	panic("not used by these tests")
}

func (s *fakeQueueStore) queued() []queuedCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]queuedCall(nil), s.outbound...)
}

// fakeSessionStore reports a fixed declaration per subscription. Only the read
// side is exercised here: the conversation path never creates a session.
type fakeSessionStore struct {
	// declared is what every subscription reports, keyed by subscription id when
	// a test needs them to differ.
	declared *RelaySession
	bySubID  map[string]*RelaySession
}

// Declaration waits for a first relay when it has none, which is what the real
// store does: a cold connection blocks for a relay to appear rather than
// reporting that it serves nothing.
func (s *fakeSessionStore) Declaration(ctx context.Context, _, subscriptionID string) (*RelaySession, error) {
	declared := s.declared
	if s.bySubID != nil {
		declared = s.bySubID[subscriptionID]
	}
	if declared != nil {
		return declared, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (s *fakeSessionStore) PeekDeclaration(_ context.Context, _, subscriptionID string) (*RelaySession, error) {
	if s.bySubID != nil {
		return s.bySubID[subscriptionID], nil
	}
	return s.declared, nil
}

func (s *fakeSessionStore) LiveSessions(_ context.Context, _, subscriptionID string) ([]*RelaySession, error) {
	declared := s.declared
	if s.bySubID != nil {
		declared = s.bySubID[subscriptionID]
	}
	if declared == nil {
		return nil, nil
	}
	return []*RelaySession{declared}, nil
}

func (s *fakeSessionStore) CreateSession(context.Context, *TunnelKey, *RelaySession, string) (string, error) {
	return "", errors.New("not used")
}

func (s *fakeSessionStore) ResolveSession(context.Context, string, string) (*RelaySession, error) {
	return nil, ErrRelaySessionGone
}

func (s *fakeSessionStore) TouchSession(context.Context, string) error { return nil }
func (s *fakeSessionStore) EndSession(context.Context, string) error   { return nil }

// fakeSubscriptionStore offers a fixed set of subscriptions.
type fakeSubscriptionStore struct {
	subscriptions []*Subscription
}

func (s *fakeSubscriptionStore) GetSubscriptions(context.Context, string) ([]*Subscription, error) {
	if s.subscriptions == nil {
		return []*Subscription{{ID: "sub-default", Name: "default"}}, nil
	}
	return s.subscriptions, nil
}

func newTunnelSession(t *testing.T, store *fakeQueueStore, declared *RelaySession) ConnectionTransport {
	t.Helper()
	return newTunnelSessionWith(t, store, &fakeSessionStore{declared: declared}, &fakeSubscriptionStore{}, nil)
}

func newTunnelSessionWith(
	t *testing.T,
	store *fakeQueueStore,
	sessions RelaySessionStore,
	subscriptions SubscriptionStore,
	tags []Tag,
) ConnectionTransport {
	t.Helper()

	connection := NewTunnelConnection("conn-1", store, sessions, subscriptions)
	request, err := newTransportRequest(context.Background(), connection, "convo-1", tags)
	if err != nil {
		t.Fatalf("newTransportRequest: %v", err)
	}
	session, err := connection.newTransport(context.Background(), request)
	if err != nil {
		t.Fatalf("newTransport: %v", err)
	}
	if err := session.start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = session.close(context.Background()) })
	return session
}

// The server completes its own handshake before connecting, so the tools it
// reported then are used without a round trip through the queue.
func TestTunnelUsesToolsReportedAtConnectTime(t *testing.T) {
	store := newFakeQueueStore()
	session := newTunnelSession(t, store, &RelaySession{
		Tools: []*ToolDefinition{{Name: "echo"}},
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

func TestTunnelCallToolQueuesAndDecodesTypedContent(t *testing.T) {
	store := newFakeQueueStore()
	store.reply = `{"content":[{"type":"text","text":"done"}],"structuredContent":{"ok":true}}`

	session := newTunnelSession(t, store, &RelaySession{})

	result, err := session.callTool(context.Background(), &ToolCall{Params: &sdk.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hi"},
		Meta:      sdk.Meta{"com.partite/conversation": "conv-1"},
	}})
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
	// The conversation travels with the message so a relay can tell running
	// instances apart.
	if queued[0].request.ConversationID != "convo-1" {
		t.Errorf("queued conversation id = %q, want convo-1", queued[0].request.ConversationID)
	}
	// Conversation metadata has to survive the trip through the queue.
	if body := string(queued[0].request.Message); !strings.Contains(body, "com.partite/conversation") {
		t.Errorf("queued request lost its _meta: %s", body)
	}
}

// A protocol error from the server must surface as an error, not an empty result.
func TestTunnelCallToolSurfacesProtocolErrors(t *testing.T) {
	store := newFakeQueueStore()
	store.replyError = `{"code":-32602,"message":"Unknown tool: nope"}`

	session := newTunnelSession(t, store, &RelaySession{})

	_, err := session.callTool(context.Background(), &ToolCall{Params: &sdk.CallToolParams{Name: "nope"}})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "Unknown tool") {
		t.Errorf("error does not carry the server's message: %v", err)
	}
}

// The async path hands the call off with a correlation key and does not wait.
func TestTunnelCallToolAsyncQueuesWithCorrelationKey(t *testing.T) {
	store := newFakeQueueStore()
	session := newTunnelSession(t, store, &RelaySession{})

	async, ok := session.(asyncTransport)
	if !ok {
		t.Fatalf("session %T does not support async delivery", session)
	}

	key := serializable.NewMap(serializable.ObjectProperty{
		Key:   "conversation_id",
		Value: serializable.VString("conv-1"),
	})
	if err := async.callToolAsync(context.Background(), &ToolCall{Params: &sdk.CallToolParams{Name: "echo"}}, key); err != nil {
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

// A relay that re-declares changes the subscription's entry in the store, and a
// conversation that is already open has to see it. Holding a copy on the session
// is what would break this: a redeployed application would change the store while
// every open conversation carried on with the list it started with.
func TestTunnelReadsTheDeclaredToolsEveryTime(t *testing.T) {
	store := newFakeQueueStore()
	sessions := &fakeSessionStore{declared: &RelaySession{
		Tools: []*ToolDefinition{{Name: "echo"}},
	}}
	session := newTunnelSessionWith(t, store, sessions, &fakeSubscriptionStore{}, nil)

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("expected the declared tool, got %v", tools)
	}

	// The relay re-declares with a different list.
	sessions.declared = &RelaySession{
		Tools: []*ToolDefinition{{Name: "echo"}, {Name: "search"}},
	}

	tools, err = session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools after re-declaration: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("the session did not see the re-declaration, got %v", tools)
	}
	if queued := store.queued(); len(queued) != 0 {
		t.Fatalf("the store already had the list; nothing should have been queued, got %d", len(queued))
	}
}

// Destroying a session tells no relay anything. The protocol has no session
// lifecycle, and a relay reclaims what it holds on its own idle timeout.
func TestTunnelDestroyQueuesNothing(t *testing.T) {
	store := newFakeQueueStore()
	session := newTunnelSession(t, store, &RelaySession{})

	if err := session.close(context.Background()); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if queued := store.queued(); len(queued) != 0 {
		t.Fatalf("destroy queued %d messages, want none", len(queued))
	}

	// destroy runs again from the test cleanup, and must not panic.
	if err := session.close(context.Background()); err != nil {
		t.Fatalf("second destroy: %v", err)
	}
}

// An offline relay is the good path, not a failure: the declaration it left
// behind is what a conversation is offered, and a call waits in the queue while
// the agent run suspends.
func TestTunnelServesTheRetainedDeclarationWhileOffline(t *testing.T) {
	store := newFakeQueueStore()

	// Nothing is attached; this is what the last relay to disconnect declared.
	session := newTunnelSession(t, store, &RelaySession{
		Tools: []*ToolDefinition{{Name: "echo"}},
	})

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("expected the retained declaration, got %v", tools)
	}
	if queued := store.queued(); len(queued) != 0 {
		t.Fatalf("the declaration is the answer; nothing should be queued, got %d", len(queued))
	}
}

// A conversation whose tags match no subscription is a configuration mistake, and
// has to say so rather than queueing work nothing will ever take.
func TestTunnelRejectsConversationMatchingNoSubscription(t *testing.T) {
	connection := NewTunnelConnection("conn-1", newFakeQueueStore(), &fakeSessionStore{}, &fakeSubscriptionStore{
		subscriptions: []*Subscription{
			{ID: "sub-dev", Name: "dev", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		},
	})

	request, err := newTransportRequest(context.Background(), connection, "convo-1", []Tag{{Name: "env", Value: "prod"}})
	if err != nil {
		t.Fatalf("newTransportRequest: %v", err)
	}
	_, err = connection.newTransport(context.Background(), request)

	var noMatch *ErrNoMatchingSubscription
	if !errors.As(err, &noMatch) {
		t.Fatalf("expected an ErrNoMatchingSubscription, got %v", err)
	}
	if noMatch.ConnectionID != "conn-1" {
		t.Fatalf("expected the error to name the connection, got %q", noMatch.ConnectionID)
	}
}

// A conversation matching several subscriptions is offered one relay's list, not
// a merge of several. Merging existed to stop a call reaching a relay that could
// not serve it, and routing does that now — so the honest answer is a single
// coherent surface, and the newest declaration is the one to show.
func TestTunnelToolsComeFromTheNewestDeclaration(t *testing.T) {
	older := time.Now().Add(-time.Hour)
	sessions := &fakeSessionStore{bySubID: map[string]*RelaySession{
		"sub-a": {
			Tools:     []*ToolDefinition{{Name: "shared"}, {Name: "only-a"}},
			CreatedAt: older,
		},
		"sub-b": {
			Tools:     []*ToolDefinition{{Name: "shared"}, {Name: "only-b"}},
			CreatedAt: time.Now(),
		},
	}}
	subscriptions := &fakeSubscriptionStore{subscriptions: []*Subscription{
		{ID: "sub-a", Name: "a", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		{ID: "sub-b", Name: "b"},
	}}

	session := newTunnelSessionWith(t, newFakeQueueStore(), sessions, subscriptions,
		[]Tag{{Name: "env", Value: "dev"}})

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}

	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	if len(tools) != 2 || names[0] != "shared" || names[1] != "only-b" {
		t.Fatalf("expected the newest subscription's list, got %v", names)
	}
}

// The reply is decoded by whichever process picks it up, so the exported
// decoder has to handle the full range of content.
func TestDecodeQueuedToolResult(t *testing.T) {
	result, err := DecodeQueuedToolResult(json.RawMessage(`{"jsonrpc":"2.0","id":"r1","result":{
		"content":[
			{"type":"text","text":"hello"},
			{"type":"resource","resource":{"uri":"x://1","mimeType":"application/vnd.example.report+json","text":"{}"}}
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
	if embedded.Resource.MIMEType != "application/vnd.example.report+json" {
		t.Errorf("resource mime type lost: %q", embedded.Resource.MIMEType)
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

// When no relay has ever served a conversation's subscriptions, the first relay
// to attach to any of them is the one waited for, not only one on the first
// subscription.
func TestTunnelWaitsForAFirstRelayOnAnySubscription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := NewMemRelaySessionStore(time.Hour)
		defer sessions.Close()
		connection := NewTunnelConnection("conn-1", newFakeQueueStore(), sessions, &fakeSubscriptionStore{subscriptions: []*Subscription{
			{ID: "sub-a", Name: "a"},
			{ID: "sub-b", Name: "b"},
		}})
		request, err := newTransportRequest(context.Background(), connection, "convo-1", nil)
		if err != nil {
			t.Fatalf("newTransportRequest: %v", err)
		}
		transport, err := connection.newTransport(context.Background(), request)
		if err != nil {
			t.Fatalf("newTransport: %v", err)
		}
		defer transport.close(context.Background())

		// Starting reads the declared tools, so it waits for a first relay. The
		// deadline ends a wait on the wrong subscription, in the bubble's time.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var startErr error
		started := make(chan struct{})
		go func() {
			defer close(started)
			startErr = transport.start(ctx)
		}()
		synctest.Wait()

		if _, err := sessions.CreateSession(context.Background(), &TunnelKey{ID: "key-b", ConnectionID: "conn-1", SubscriptionID: "sub-b"},
			&RelaySession{Tools: []*ToolDefinition{{Name: "from-b"}}}, ""); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		<-started
		if startErr != nil {
			t.Fatalf("start: %v", startErr)
		}
		tools, err := transport.getTools(context.Background())
		if err != nil {
			t.Fatalf("getTools: %v", err)
		}
		if len(tools) != 1 || tools[0].Name != "from-b" {
			t.Fatalf("expected the tools of the relay on sub-b, got %v", tools)
		}
	})
}
