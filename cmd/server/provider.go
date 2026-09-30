package main

import (
	"context"
	"net/http"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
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
	// TunnelStores reads what a relay is matched and admitted against.
	//
	// Both are configuration, so both come from wherever configuration lives,
	// while the queue a relay serves and the record of which relays are attached
	// belong to the engine. In cloud mode this is valid only after
	// McpConnectionStore, which is where the client it reads through is built.
	TunnelStores() (mcp.SubscriptionStore, mcp.TunnelKeyStore)

	MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, eventHooks []eventhooks.EventHook) rest.MeshProvider
	MemoryService() *memory.Service
	APIKeyResolver() authz.APIKeyResolver
	WebhookDestinationResolver() rest.WebhookDestinationResolver
	RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway)
	Close()
}

func newTxDispatcherWrapper(rootContext context.Context, db *tx.DB) func(parentCtx context.Context, fn func(ctx context.Context) error) {
	return func(parentCtx context.Context, fn func(ctx context.Context) error) {
		ctx, commit, done, err := db.TransactionCtx(eventhooks.WithHooksFrom(rootContext, parentCtx), nil)
		if err != nil {
			log.Error(ctx, "failed to start transaction", "error", err)
			return
		}
		defer done()
		err = fn(ctx)
		if err != nil {
			return
		}
		err = commit()
		if err != nil {
			log.Error(ctx, "failed to commit transaction", "error", err)
		}
	}
}
