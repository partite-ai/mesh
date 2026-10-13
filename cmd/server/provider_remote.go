package main

import (
	"context"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/particle"
	remoteruntime "github.com/partite-ai/mesh/pkg/remotestore/runtime"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
)

type remoteConfigProvider struct {
	db           *tx.DB
	serverURL    *url.URL
	apiKeyID     string
	apiKeySecret string

	// mcpConnectionStore reads connections and their subscriptions over HTTP, and
	// tunnelKeyStore has the configuration server check the credentials relays
	// present. Both are kept so the several callers that need them share one.
	mcpConnectionStore *remoteruntime.McpConnectionStore
	tunnelKeyStore     *remoteruntime.McpTunnelKeyStore

	particleService *particle.Service
	particleLoader  particle.Loader
	memoryService   *memory.Service

	// webhookRuntime runs webhook handlers. Their code is fetched through
	// blobCache, which may be nil.
	webhookRuntime *webhook.Runtime
	blobCache      remoteruntime.BlobCache
}

func newRemoteConfigProvider(
	ctx context.Context,
	db *tx.DB,
	serverURL *url.URL,
	apiKeyID, apiKeySecret string,
	particleService *particle.Service,
	particleLoader particle.Loader,
	webhookRuntime *webhook.Runtime,
	blobCache remoteruntime.BlobCache,
	memorySettings memorySettings,
) (*remoteConfigProvider, error) {
	held, err := memorySettings.openMemory(ctx,
		remoteruntime.NewMemoryConfiguration(serverURL, apiKeyID, apiKeySecret))
	if err != nil {
		return nil, err
	}
	return &remoteConfigProvider{
		db:              db,
		serverURL:       serverURL,
		apiKeyID:        apiKeyID,
		apiKeySecret:    apiKeySecret,
		particleService: particleService,
		particleLoader:  particleLoader,
		memoryService:   held,
		webhookRuntime:  webhookRuntime,
		blobCache:       blobCache,
	}, nil
}

func (p *remoteConfigProvider) MemoryService() *memory.Service {
	return p.memoryService
}

func (p *remoteConfigProvider) McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore {
	p.mcpConnectionStore = remoteruntime.NewMcpConnectionStore(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
		mcpRequestStore,
		relaySessionStore,
		nil,
	)
	return p.mcpConnectionStore
}

// TunnelStores reads both from the configuration server.
//
// A relay attaches to the engine wherever configuration lives, because the engine
// holds the queue its work is waiting in and the record of which relays are
// attached. Subscriptions and credentials are configuration, so they are read
// from the server that holds them — the credentials by asking it to check one,
// never by copying it here.
func (p *remoteConfigProvider) TunnelStores() (mcp.SubscriptionStore, mcp.TunnelKeyStore) {
	if p.tunnelKeyStore == nil {
		p.tunnelKeyStore = remoteruntime.NewMcpTunnelKeyStore(p.serverURL, p.apiKeyID, p.apiKeySecret)
	}
	return p.mcpConnectionStore, p.tunnelKeyStore
}

func (p *remoteConfigProvider) MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int) rest.MeshProvider {
	return remoteruntime.NewMeshProvider(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
		mcpGateway,
		p.db,
		checkpointer,
		dispatcher,
		eventHooks,
		maxIterations,
		p.particleService,
		p.particleLoader,
		p.memoryService,
	)
}

func (p *remoteConfigProvider) APIKeyResolver() authz.APIKeyResolver {
	return remoteruntime.NewAPIKeyResolver(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
	)
}

func (p *remoteConfigProvider) WebhookDestinationResolver() rest.WebhookDestinationResolver {
	return remoteruntime.NewWebhookDestinationResolver(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
		p.blobCache,
		p.webhookRuntime,
	)
}

func (p *remoteConfigProvider) RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway) {
}

func (p *remoteConfigProvider) Close() {
	p.memoryService.Close()
}
