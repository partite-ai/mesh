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
	SIHRuntimeInfoStore() mcp.SIHConnectionRuntimeInfoStore
	RegisterMcpQueueAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, changeNotifier changenotifier.ChangeNotifier)
}

type configProvider interface {
	McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, sihRuntimeInfoStore mcp.SIHConnectionRuntimeInfoStore) mcp.ConnectionStore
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
