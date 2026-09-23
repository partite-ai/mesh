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
)

type remoteConfigProvider struct {
	db           *tx.DB
	serverURL    *url.URL
	apiKeyID     string
	apiKeySecret string

	particleService *particle.Service
	particleLoader  particle.Loader
	memoryService   *memory.Service
}

func newRemoteConfigProvider(
	ctx context.Context,
	db *tx.DB,
	serverURL *url.URL,
	apiKeyID, apiKeySecret string,
	particleService *particle.Service,
	particleLoader particle.Loader,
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
	}, nil
}

func (p *remoteConfigProvider) MemoryService() *memory.Service {
	return p.memoryService
}

func (p *remoteConfigProvider) McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, sihRuntimeInfoStore mcp.SIHConnectionRuntimeInfoStore) mcp.ConnectionStore {
	return remoteruntime.NewMcpConnectionStore(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
		mcpRequestStore,
		sihRuntimeInfoStore,
		mcp.NewLocalStdioExecutor(),
		nil,
	)
}

func (p *remoteConfigProvider) MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, eventHooks []eventhooks.EventHook) rest.MeshProvider {
	return remoteruntime.NewMeshProvider(
		p.serverURL,
		p.apiKeyID,
		p.apiKeySecret,
		mcpGateway,
		mesh.SimpleDispatcherProvider(newTxDispatcherWrapper(ctx, p.db)),
		eventHooks,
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
	)
}

func (p *remoteConfigProvider) RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway) {
}

func (p *remoteConfigProvider) Close() {
	p.memoryService.Close()
}
