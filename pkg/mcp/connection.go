package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConnectionStore interface {
	GetConnection(ctx context.Context, id string) (Connection, error)
}

type Connection interface {
	ID() string
	createSession(ctx context.Context) (ConnectionSession, error)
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

// ConnectionSession is a live session with one MCP server. Transports differ in
// how they carry messages and which protocol revision they negotiate; this
// interface is in terms of what the gateway needs from them.
type ConnectionSession interface {
	// start opens the session, performing whatever handshake the transport and
	// negotiated protocol version require.
	start(ctx context.Context) error

	// alive reports whether the session can still be used. Nothing revives a
	// session whose peer has gone: a stdio server owns a process that will not
	// be restarted, so the session has to be replaced. A cache must not hand out
	// a session that is not alive.
	alive() bool

	// getTools returns the server's tools, cached for the life of the session.
	getTools(ctx context.Context) ([]*ToolDefinition, error)

	// callTool invokes a tool and waits for its result.
	callTool(ctx context.Context, params *sdk.CallToolParams) (*sdk.CallToolResult, error)

	// destroy releases the session's resources.
	destroy(ctx context.Context) error
}

// asyncSession is implemented by transports that can hand a tool call off for
// another process to deliver, instead of holding a request open for the result.
type asyncSession interface {
	ConnectionSession

	// callToolAsync queues a tool call. The result is delivered out of band and
	// correlated back to the caller with responseCorrelationKey.
	callToolAsync(ctx context.Context, params *sdk.CallToolParams, responseCorrelationKey serializable.Value) error
}
