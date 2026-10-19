package main

import (
	"context"
	"net/http"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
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

	RegisterMcpQueueAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, changeNotifier changenotifier.ChangeNotifier)
}

type configProvider interface {
	McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore

	TunnelStores() (mcp.SubscriptionStore, mcp.TunnelKeyStore)
	MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int, maxToolFailures int, maxToolFailuresPerTool int) rest.MeshProvider
	MemoryService() *memory.Service
	APIKeyResolver() authz.APIKeyResolver
	WebhookDestinationResolver() rest.WebhookDestinationResolver
	AccessPointResolver() accesspoint.Resolver
	PolicySource() rest.PolicySource
	Credentials() credential.Service
	RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway)
	Close()
}
