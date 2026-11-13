package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConnectionStore interface {
	GetConnection(ctx context.Context, id string) (Connection, error)
}

type Connection interface {
	ID() string
	newTransport(ctx context.Context, req *transportRequest) (ConnectionTransport, error)
}

// transportRequest describes the conversation a session is being created for.
//
// Most transports ignore it. A tunnel uses it to pick the subscription that
// serves this conversation and to stamp the tags a relay's criteria are matched
// against.
type transportRequest struct {
	conversationID string

	// tags are the conversation's tags, not the request's. A session is cached
	// per conversation, so choosing a subscription from a single request's tags
	// would be wrong for the next request in the same conversation.
	tags []Tag

	// subscriptions are a tunnel connection's subscriptions, read when the
	// operation was prepared.
	subscriptions []*Subscription
}

// newTransportRequest reads what opening a transport to connection needs, for
// the conversation with conversationID and tags. It only reads, and it runs
// where the operation is prepared.
func newTransportRequest(ctx context.Context, connection Connection, conversationID string, tags []Tag) (*transportRequest, error) {
	request := &transportRequest{conversationID: conversationID, tags: tags}
	if tunnel, ok := connection.(*tunnelConnection); ok {
		subscriptions, err := tunnel.subscriptionStore.GetSubscriptions(ctx, tunnel.id)
		if err != nil {
			return nil, fmt.Errorf("failed to read subscriptions: %w", err)
		}
		request.subscriptions = subscriptions
	}
	return request, nil
}

type AuthFlow int

const (
	AuthFlowNone AuthFlow = iota
	AuthFlowOAuthAuthorizationCode
	AuthFlowOAuthClientCredentials
	AuthFlowBasic
	AuthFlowHeader
)

// TestableConnection is a connection that can be checked before it is used.
type TestableConnection interface {
	Connection

	// Test reports whether the connection works: whether the endpoint is
	// reachable, speaks MCP, and accepts whatever authorization the connection
	// carries. When the server was reached and turned that authorization down the
	// error is an *UnauthorizedError; any other error means the endpoint could not
	// be reached or does not speak MCP.
	Test(ctx context.Context) error
}

// ConnectionTransport is a live session with one MCP server. Transports differ in
// how they carry messages and which protocol revision they negotiate; this
// interface is in terms of what the gateway needs from them.
type ConnectionTransport interface {
	// start opens the session, performing whatever handshake the transport and
	// negotiated protocol version require.
	start(ctx context.Context) error

	// alive reports whether the session can still be used. Nothing revives a
	// session whose peer dropped it: an HTTP server that dropped it will not take
	// it back, so the session has to be replaced. A cache must not hand out a
	// session that is not alive.
	alive() bool

	// getTools returns the server's tools, cached for the life of the session.
	getTools(ctx context.Context) ([]*ToolDefinition, error)

	// callTool invokes a tool and waits for its result.
	callTool(ctx context.Context, call *ToolCall) (*sdk.CallToolResult, error)

	// readResource reads a resource the server returned.
	readResource(ctx context.Context, uri string) (*sdk.ReadResourceResult, error)

	// destroy releases the session's resources.
	close(ctx context.Context) error
}

// asyncTransport is implemented by transports that can hand a tool call or a
// resource read off for another process to deliver, instead of holding a request open for the result.
type asyncTransport interface {
	ConnectionTransport

	// callToolAsync queues a tool call. The result is delivered out of band and
	// correlated back to the caller with responseCorrelationKey.
	callToolAsync(ctx context.Context, call *ToolCall, responseCorrelationKey serializable.Value) error

	// readResourceAsync queues a resource read, delivered the same way.
	readResourceAsync(ctx context.Context, uri string, responseCorrelationKey serializable.Value) error
}

const methodReadResource = "resources/read"

// ToolCall is one invocation: what to call, and which definition of it the
// arguments were built from.
//
// The hash travels with the call because the model answers in the shape of the
// definition it was shown, and only a provider offering that same definition can
// serve those arguments. A transport with one peer checks it; the tunnel routes
// on it.
type ToolCall struct {
	Params *sdk.CallToolParams

	// DefinitionHash is [ToolDefinition.Hash] of the definition the caller was
	// shown. It is empty for a call that did not come from a declared tool list,
	// such as a connection test.
	DefinitionHash string
}
