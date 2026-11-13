package main

import (
	"context"
	"net/http"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
)

type mcpQueueProvider interface {
	McpRequestStore(changeNotifier changenotifier.ChangeNotifier) mcp.QueueRequestStore

	// RelaySessionStore holds which relays are serving a subscription and what
	// each declared. It is runtime, so it belongs to the engine relays reach
	// rather than to wherever configuration lives.
	RelaySessionStore() mcp.RelaySessionStore

	// RegisterMcpQueueAPIs registers the relay-facing endpoints, which take no
	// API key: relays authenticate with a tunnel key.
	RegisterMcpQueueAPIs(mux *http.ServeMux, changeNotifier changenotifier.ChangeNotifier)
}

// meshBuilder builds meshes: for the APIs to queue requests on, and for the
// conversations work runs in, with their boundaries.
type meshBuilder interface {
	rest.MeshProvider
	GetConversationMesh(ctx context.Context, convo *convruntime.Conversation) (*mesh.Mesh, error)
}

type configProvider interface {
	McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore

	TunnelStores() (mcp.SubscriptionStore, mcp.TunnelKeyStore)
	MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int, maxToolFailures int, maxToolFailuresPerTool int, decisions boundary.DecisionRecorder) meshBuilder
	MemoryService() *memory.Service
	APIKeyResolver() authz.APIKeyResolver
	WebhookDestinationResolver() rest.WebhookDestinationResolver
	AccessPointResolver() accesspoint.Resolver
	BoundarySource() rest.BoundarySource
	Credentials() credential.Service
	RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway, conversations *convruntime.ConversationStore)
	Close()
}
