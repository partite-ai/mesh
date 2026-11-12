package mcp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A ResponseWatcher waits for replies to arrive.
type ResponseWatcher interface {
	Wait(ctx context.Context) error
	Close()
}

// AsyncResponse is a reply claimed to resume the run waiting for it.
type AsyncResponse struct {
	ID             string
	Response       *QueueRequest
	CorrelationKey serializable.Value
	// Attempts is how many times resuming the run with it has failed.
	Attempts int
}

type QueueRequestStore interface {
	// CreateRequest queues a request whose reply resumes a suspended run, named by
	// responseCorrelationKey.
	CreateRequest(ctx context.Context, connectionID, requestID string, responseCorrelationKey serializable.Value, message *QueueRequest) error

	// SendSynchronousRequest queues a request and waits for the reply itself.
	//
	// Queueing and waiting are one operation because they cannot be composed correctly
	// from outside. The request has to be durable before the wait begins: waiting here
	// means waiting for another process to take it, and nothing can take a row it
	// cannot see — so an enqueue left inside the caller's transaction would wait for a
	// relay that could never claim it, while holding open the transaction that hides
	// it. There is no correlation key because there is nobody to resume: the reply
	// belongs to the caller, who is still here.
	SendSynchronousRequest(ctx context.Context, connectionID, requestID string, message *QueueRequest) (*QueueRequest, error)
	CreateNotification(ctx context.Context, connectionID string, message *QueueRequest) error

	// TakeOutboundRequest delivers the oldest message whose tags satisfy the
	// subscription's criteria and that this relay can serve, and mints the
	// receipt the relay ends it with.
	//
	// Matching happens here, at poll time, so a message is never bound to a
	// subscription and a newly configured one immediately drains work already
	// waiting. toolHashes is what this relay declared: a call carries the hash of
	// the definition it was built from, so only a relay offering that exact
	// definition can claim it. capabilities are what this relay's server
	// declared: a message that needs one, such as a resources/read, goes only to
	// a relay declaring it.
	TakeOutboundRequest(ctx context.Context, connectionID string, subscription *Subscription, toolHashes []string, capabilities []string, leaseTime optional.Optional[time.Duration]) (*DeliveredRequest, error)

	// The three ways a delivery ends, all keyed by its receipt. A receipt that no
	// longer matches reports ErrUnknownReceipt, which is the fence working: the
	// request was completed, released, or handed on when the lease expired.
	CompleteRequest(ctx context.Context, receipt string, content *QueueRequest) error
	ExtendRequestLease(ctx context.Context, receipt string, leaseTime optional.Optional[time.Duration]) error
	ReleaseRequest(ctx context.Context, receipt string) error

	// ClaimAsyncResponse claims the oldest reply that has a run to resume and
	// is due at now, in the caller's transaction on the queue's database. It
	// reports false when there is none.
	ClaimAsyncResponse(ctx context.Context, now time.Time) (*AsyncResponse, bool, error)

	// RetryAsyncResponse puts off a reply that failed to resume its run until
	// retryAt, and counts the attempt.
	RetryAsyncResponse(ctx context.Context, id string, retryAt time.Time) error

	// NextAsyncResponseRetry returns when the earliest put-off reply is due.
	// It reports false when none is.
	NextAsyncResponseRetry(ctx context.Context) (time.Time, bool, error)

	// WatchAsyncResponses wakes a deliverer waiting for a reply to claim. It
	// is waited on with no transaction open.
	WatchAsyncResponses() ResponseWatcher

	// The sweep that fails calls and reads no attached relay can serve.
	StalledRequestStore
}

// QueueRequest is one message on a connection's queue.
type QueueRequest struct {
	// ConversationID is the conversation whose run produced this message. It is
	// informational: mesh never reads it back, and a relay uses it only to tell
	// running instances apart.
	ConversationID string          `json:"conversation_id,omitempty"`
	Message        json.RawMessage `json:"message,omitempty"`

	// Tags are the tags of the conversation that produced this message. A relay's
	// subscription criteria are matched against them when it polls, which is why
	// they travel with the message rather than being resolved at enqueue time.
	Tags []Tag `json:"tags,omitempty"`

	// RequiredTool is the tool this message calls, and RequiredToolHash the hash
	// of the definition the call was built from. Both are empty for anything that
	// is not a tool call.
	RequiredTool     string `json:"required_tool,omitempty"`
	RequiredToolHash string `json:"required_tool_hash,omitempty"`

	// RequiredCapability is the server capability a relay must have declared to
	// serve this message: resources for a resources/read. It is empty for a tool
	// call.
	RequiredCapability string `json:"required_capability,omitempty"`
}

// capabilityResources is the capability a server declares when it can read
// resources.
const capabilityResources = "resources"

type tunnelConnection struct {
	id                string
	requestStore      QueueRequestStore
	sessionStore      RelaySessionStore
	subscriptionStore SubscriptionStore
}

func NewTunnelConnection(
	id string,
	requestStore QueueRequestStore,
	sessionStore RelaySessionStore,
	subscriptionStore SubscriptionStore,
) *tunnelConnection {
	return &tunnelConnection{
		id:                id,
		requestStore:      requestStore,
		sessionStore:      sessionStore,
		subscriptionStore: subscriptionStore,
	}
}

func (c *tunnelConnection) ID() string {
	return c.id
}

// AttachedRelays returns the relays serving one of this connection's
// subscriptions, for reporting. Nothing routes on the answer.
func (c *tunnelConnection) AttachedRelays(ctx context.Context, subscriptionID string) ([]*RelaySession, error) {
	return c.sessionStore.LiveSessions(ctx, c.id, subscriptionID)
}

func (c *tunnelConnection) newTransport(ctx context.Context, req *transportRequest) (ConnectionTransport, error) {
	if req == nil {
		return nil, fmt.Errorf("a tunnel transport needs the subscriptions of its connection")
	}
	tags := req.tags
	subscriptions := req.subscriptions

	// Every subscription the conversation is eligible for. Subscriptions do not
	// rank against each other, and any of their relays may take the message, so the
	// tool list has to be what they all have in common.
	matching := MatchingSubscriptions(subscriptions, tags)
	if len(matching) == 0 {
		// A mistyped tag is a mistake and says so here. A relay that is merely
		// offline is the good path and does not reach this.
		return nil, &ErrNoMatchingSubscription{ConnectionID: c.id, Tags: tags}
	}

	// The conversation's own id travels with every message. A relay may use it to
	// tell running instances apart and nothing else reads it, so an operation
	// with no conversation — the explore path — gets a fresh one: it is genuinely
	// its own instance and sharing an id would drop it into whatever the last
	// caller left behind.
	conversationID := req.conversationID
	if conversationID == "" {
		conversationID = generateConversationID()
	}

	return &tunnelTransport{
		connection:     c,
		subscriptions:  matching,
		tags:           tags,
		conversationID: conversationID,
		done:           make(chan struct{}),
	}, nil
}

// tunnelTransport drives the tunnel transport, where the MCP server connects
// outwards and requests are exchanged through a durable queue.
//
// Requests are built and results parsed with the SDK's types, but the dispatch is
// mesh's own: a reply may be delivered by a different process, and a call to an
// offline relay has to wait in the queue rather than fail, which no synchronous
// transport can do.
type tunnelTransport struct {
	toolCache
	connection *tunnelConnection

	// subscriptions are every subscription this conversation matches. The tool
	// list is their least common denominator.
	subscriptions []*Subscription

	// tags travel with each queued message, for a relay's criteria to be matched
	// against when it polls.
	tags []Tag

	conversationID string
	done           chan struct{}
	closeOnce      sync.Once
}

var _ TunnelConnection = (*tunnelConnection)(nil)

var _ ConnectionTransport = (*tunnelTransport)(nil)
var _ asyncTransport = (*tunnelTransport)(nil)

func (s *tunnelTransport) start(ctx context.Context) error {
	// A relay declared what it serves when it attached, so the stored runtime
	// info stands in for a handshake here. It outlives the relay being attached,
	// which is what lets a call to an offline relay be queued rather than fail.
	//
	// Nothing is cached on the session. A relay that re-declares updates the
	// subscription's entry in the store, and a session holding a copy would never
	// see it: a redeployed application would change the store while every open
	// conversation carried on with the list it started with.
	_, err := s.declaredTools(ctx)
	return err
}

// declaredTools returns the tool list to offer this conversation.
//
// It is one relay's declaration, not a merge of several. Merging was there to
// stop a call reaching a relay that could not serve it, and routing does that
// properly now: a call carries the hash of the definition it was built from and
// only a relay declaring that hash can claim it. So the honest list is a single
// coherent server's surface, and the newest attached relay's is the one to show —
// during a deploy that is the version being rolled out.
//
// With nothing attached anywhere, it is whatever the last relay to disconnect
// declared. That is what lets a call to an offline provider be queued instead of
// failing.
func (s *tunnelTransport) declaredTools(ctx context.Context) ([]*ToolDefinition, error) {
	newest, err := s.newestDeclaration(ctx)
	if err != nil || newest == nil {
		return nil, err
	}
	return newest.Tools, nil
}

// newestDeclaration picks the most recent declaration across the subscriptions
// this conversation matches.
//
// Every subscription is peeked before anything waits, because one of them having
// nothing to say is not a reason to block when another has tools. Only a
// conversation whose subscriptions have all never seen a relay waits for one.
func (s *tunnelTransport) newestDeclaration(ctx context.Context) (*RelaySession, error) {
	var newest *RelaySession
	for _, sub := range s.subscriptions {
		declared, err := s.connection.sessionStore.PeekDeclaration(ctx, s.connection.id, sub.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to read what subscription %s offers: %w", sub.Name, err)
		}
		if declared == nil {
			continue
		}
		if newest == nil || declared.CreatedAt.After(newest.CreatedAt) {
			newest = declared
		}
	}
	if newest != nil {
		return newest, nil
	}

	// Nothing has ever declared. Wait for a first relay rather than reporting that
	// the connection serves nothing. It may attach to any of the subscriptions,
	// so wait on all of them and stop waiting on the rest once one declares.
	waitCtx, stopWaiting := context.WithCancel(ctx)
	defer stopWaiting()
	type waitResult struct {
		declared *RelaySession
		err      error
	}
	results := make(chan waitResult, len(s.subscriptions))
	for _, sub := range s.subscriptions {
		go func() {
			declared, err := s.connection.sessionStore.Declaration(waitCtx, s.connection.id, sub.ID)
			if err != nil {
				err = fmt.Errorf("failed to read what subscription %s offers: %w", sub.Name, err)
			}
			results <- waitResult{declared, err}
		}()
	}
	first := <-results
	return first.declared, first.err
}

// alive reports whether the session is still usable. There is no peer connection
// to lose here: requests go through a durable queue, so the session is usable
// until it is destroyed.
func (s *tunnelTransport) alive() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// getTools reads the store rather than a copy, so a relay that re-declares is
// seen by conversations that are already open.
//
// There is no fallback to asking the provider: a relay declares its tools when it
// attaches or it is refused, so the store is the answer whether or not anything is
// attached right now.
func (s *tunnelTransport) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.declaredTools(ctx)
}

// readResource queues a resources/read and waits for a relay whose server reads
// resources to answer it.
func (s *tunnelTransport) readResource(ctx context.Context, uri string) (*sdk.ReadResourceResult, error) {
	return sendQueuedRequest[sdk.ReadResourceResult](ctx, s, methodReadResource, &sdk.ReadResourceParams{URI: uri}, nil)
}

// readResourceAsync queues a resources/read whose reply resumes a suspended
// run, the way callToolAsync does for a tool call.
func (s *tunnelTransport) readResourceAsync(ctx context.Context, uri string, responseCorrelationKey serializable.Value) error {
	requestID := generateRequestID()
	message, err := encodeQueuedRequest(requestID, methodReadResource, &sdk.ReadResourceParams{URI: uri})
	if err != nil {
		return err
	}
	return s.connection.requestStore.CreateRequest(ctx, s.connection.id, requestID, responseCorrelationKey, &QueueRequest{
		ConversationID:     s.conversationID,
		Message:            message,
		Tags:               s.tags,
		RequiredCapability: capabilityResources,
	})
}

func (s *tunnelTransport) callTool(ctx context.Context, call *ToolCall) (*sdk.CallToolResult, error) {
	return sendQueuedRequest[sdk.CallToolResult](ctx, s, "tools/call", call.Params, call)
}

func (s *tunnelTransport) callToolAsync(ctx context.Context, call *ToolCall, responseCorrelationKey serializable.Value) error {
	requestID := generateRequestID()
	message, err := encodeQueuedRequest(requestID, "tools/call", call.Params)
	if err != nil {
		return err
	}

	return s.connection.requestStore.CreateRequest(ctx, s.connection.id, requestID, responseCorrelationKey, &QueueRequest{
		ConversationID:   s.conversationID,
		Message:          message,
		Tags:             s.tags,
		RequiredTool:     call.Params.Name,
		RequiredToolHash: call.DefinitionHash,
	})
}

// destroy ends mesh's side of the conversation. Nothing is sent to a relay: the
// protocol has no session lifecycle, and a relay reclaims what it holds on its
// own idle timeout.
func (s *tunnelTransport) close(context.Context) error {
	s.closeOnce.Do(func() {
		close(s.done)
	})
	return nil
}

// sendQueuedRequest queues a request and waits for the server to answer it.
//
// call is set only for a tool call, and is what pins the request to relays
// declaring the definition the arguments were built from.
func sendQueuedRequest[T any](ctx context.Context, s *tunnelTransport, method string, params any, call *ToolCall) (*T, error) {
	requestID := generateRequestID()
	message, err := encodeQueuedRequest(requestID, method, params)
	if err != nil {
		return nil, err
	}

	request := &QueueRequest{
		ConversationID: s.conversationID,
		Message:        message,
		Tags:           s.tags,
	}
	if method == methodReadResource {
		request.RequiredCapability = capabilityResources
	}
	if call != nil {
		request.RequiredTool = call.Params.Name
		request.RequiredToolHash = call.DefinitionHash
	}

	queued, err := s.connection.requestStore.SendSynchronousRequest(ctx, s.connection.id, requestID, request)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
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

// DecodeQueuedToolResult reads a tool result a relay placed on the queue.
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

func generateConversationID() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		panic("failed to generate random bytes")
	}
	return hex.EncodeToString(b)
}

// DeliveredRequest is one message handed to a relay.
type DeliveredRequest struct {
	// Receipt authorizes completing, renewing or releasing this delivery, and
	// nothing else. It is minted fresh on every delivery, which is what fences a
	// relay whose lease expired out of a request another relay now holds.
	//
	// It is a credential: it must not be logged.
	Receipt string

	Request *QueueRequest
}

// ErrUnknownReceipt reports a receipt that matches no delivered request, because
// it was already completed, released, or superseded when the lease expired and the
// request went to another relay.
var ErrUnknownReceipt = errors.New("the receipt does not match a delivered request")

// GenerateReceipt mints an unguessable receipt handle.
func GenerateReceipt() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating a receipt handle: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
