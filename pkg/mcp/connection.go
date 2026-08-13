package mcp

import (
	"context"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConnectionStore interface {
	GetConnection(ctx context.Context, id string) (Connection, error)
}

type Connection interface {
	ID() string
	createSession(ctx context.Context) (ConnectionSession, error)
}

type StatefulConnection interface {
	ResumeSession(ctx context.Context, state *SessionState, cacheHooks SessionCacheHooks) StatefulSession
}

type AuthFlow int

const (
	AuthFlowNone AuthFlow = iota
	AuthFlowOAuthAuthorizationCode
	AuthFlowOAuthClientCredentials
	AuthFlowBasic
	AuthFlowHeader
)

type AuthenticatingConnection interface {
	Connection
	AuthFlow() AuthFlow
	TestCredentials(ctx context.Context) error
}

type ConnectionSession interface {
	start(ctx context.Context) error
	isValid() bool
	getTools(ctx context.Context) ([]*ToolDefinition, error)
	sendRequest(ctx context.Context, req *jsonRPCRequest) (*JSONRPCResponse, error)
	sendNotification(ctx context.Context, notif *jsonRPCNotification) error
	destroy(ctx context.Context) error
}

type StatefulSession interface {
	ConnectionSession
	IsStateful() bool
	GetState() *SessionState
	Terminate(ctx context.Context) error
}

type SessionState struct {
	SessionID string
	Tools     []*ToolDefinition
}

type asyncSession interface {
	ConnectionSession
	sendRequestAsync(ctx context.Context, req *jsonRPCRequest, responseCorrelationKey serializable.Value) error
}
