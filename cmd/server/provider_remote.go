package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/artifactcache"
	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/particle"
	remoteruntime "github.com/partite-ai/mesh/pkg/remotestore/runtime"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/watigo"
)

type remoteConfigProvider struct {
	db          *tx.DB
	credentials credential.Service
	serverURL   *url.URL
	apiToken    string
	// configCache keeps what the cloud sent for the configuration, for every
	// reader of it. boundarySource fetches the boundaries that apply, for both
	// the checks of the conversation API and the meshes conversations run.
	configCache    *remoteruntime.ConfigCache
	boundarySource *remoteruntime.BoundarySource

	// mcpConnectionStore reads connections and their subscriptions over HTTP, and
	// tunnelKeyStore has the configuration server check the credentials relays
	// present. Both are kept so the several callers that need them share one.
	mcpConnectionStore *remoteruntime.McpConnectionStore
	tunnelKeyStore     *remoteruntime.McpTunnelKeyStore

	particleService *particle.Service
	particleLoader  particle.Loader
	memoryService   *memory.Service

	// webhookRuntime runs webhook handlers. Their code is fetched into
	// artifacts, as particle artifacts are.
	webhookRuntime *webhook.Runtime
	webhookLimiter webhook.Limiter
	artifacts      *artifactcache.Cache
}

// newRemoteConfigProvider returns the provider of a mesh configured from the
// cloud at cloudBaseURL, which it reaches with the API key token
// apiToken. Particle artifacts and webhook handler code are cached in
// blobCacheDir, up to blobCacheMaxSize bytes, and configuration in
// configCacheDir, each in the default data directory when it is empty.
// Configuration is used for configCacheTTL, and after that while it is fetched
// again when staleWhileRevalidate is on.
func newRemoteConfigProvider(
	ctx context.Context,
	cloudBaseURL string,
	apiToken string,
	blobCacheDir string,
	blobCacheMaxSize int64,
	db *tx.DB,
	particleEngine *watigo.Engine,
	particleCacheDir string,
	particleMemoryLimit uint64,
	particleToolCallTimeout time.Duration,
	webhookRuntime *webhook.Runtime,
	webhookLimiter webhook.Limiter,
	filestoreBackend filestore.Backend,
	memorySettings memorySettings,
	configCacheTTL time.Duration,
	staleWhileRevalidate bool,
	configCacheDir string,
) (_ *remoteConfigProvider, err error) {
	cloudURL, err := url.Parse(cloudBaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse CLOUD_BASE_URL: %w", err)
	}
	serverURL := cloudURL.JoinPath("/remotestore/configuration/")
	credentials := remoteruntime.NewCredentialService(cloudURL.JoinPath("/remotestore/credentials/"), apiToken, configCacheTTL)

	if blobCacheDir == "" {
		blobCacheDir, err = defaultDataDir(filepath.Join("particles", "blobs"))
		if err != nil {
			return nil, fmt.Errorf("default particle blob cache dir: %w", err)
		}
	}
	// Particles and webhook handlers run from artifacts on local disk.
	artifacts, err := artifactcache.New(blobCacheDir, blobCacheMaxSize)
	if err != nil {
		return nil, fmt.Errorf("PARTICLE_BLOB_CACHE_DIR: %w", err)
	}

	if configCacheDir == "" {
		configCacheDir, err = defaultDataDir(filepath.Join("cloud", "configuration"))
		if err != nil {
			return nil, fmt.Errorf("default configuration cache dir: %w", err)
		}
	}
	configCache, err := remoteruntime.NewConfigCache(configCacheTTL, staleWhileRevalidate, configCacheDir)
	if err != nil {
		// Keeping configuration on disk is best-effort, as for particle code.
		log.Warn(ctx, "configuration cache directory unavailable; keeping configuration only in memory", "dir", configCacheDir, "error", err)
		configCache, err = remoteruntime.NewConfigCache(configCacheTTL, staleWhileRevalidate, "")
		if err != nil {
			return nil, err
		}
	}

	particleLoader := remoteruntime.NewRemoteParticleLoader(serverURL, apiToken, configCache, artifacts)
	particleService, err := particle.NewService(ctx, particle.ServiceConfig{
		Engine:      particleEngine,
		CacheDir:    particleCacheDir,
		MemoryLimit: particleMemoryLimit,
		Credentials: credentials,
		// Workspace configuration lives in the cloud; the data stays on
		// this mesh.
		InstalledParticleMountsResolver: remoteruntime.NewRemoteInstalledParticleMountsResolver(serverURL, apiToken, configCache,
			filestoreBackend, conversation.NewWorkspaceKVQueries(db)),
		Loader:          particleLoader,
		ToolCallTimeout: particleToolCallTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("particle service: %w", err)
	}
	defer func() {
		if err != nil {
			particleService.Close(ctx)
		}
	}()

	memoryService, err := memorySettings.openMemory(ctx,
		remoteruntime.NewMemoryConfiguration(serverURL, apiToken, configCache, credentials))
	if err != nil {
		return nil, err
	}
	return &remoteConfigProvider{
		db:              db,
		credentials:     credentials,
		serverURL:       serverURL,
		apiToken:        apiToken,
		configCache:     configCache,
		boundarySource:  remoteruntime.NewBoundarySource(serverURL, apiToken, configCache),
		particleService: particleService,
		particleLoader:  particleLoader,
		memoryService:   memoryService,
		webhookRuntime:  webhookRuntime,
		webhookLimiter:  webhookLimiter,
		artifacts:       artifacts,
	}, nil
}

func (p *remoteConfigProvider) MemoryService() *memory.Service {
	return p.memoryService
}

func (p *remoteConfigProvider) McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore {
	p.mcpConnectionStore = remoteruntime.NewMcpConnectionStore(
		p.serverURL,
		p.apiToken,
		p.configCache,
		p.credentials,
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
		p.tunnelKeyStore = remoteruntime.NewMcpTunnelKeyStore(p.serverURL, p.apiToken)
	}
	return p.mcpConnectionStore, p.tunnelKeyStore
}

func (p *remoteConfigProvider) MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int, maxToolFailures int, maxToolFailuresPerTool int, decisions boundary.DecisionRecorder) meshBuilder {
	return remoteruntime.NewMeshProvider(
		p.serverURL,
		p.apiToken,
		p.configCache,
		mcpGateway,
		p.credentials,
		checkpointer,
		dispatcher,
		eventHooks,
		maxIterations,
		maxToolFailures,
		maxToolFailuresPerTool,
		particle.NewToolExecutor(p.particleService, particle.NewInProcessRunner(p.db)),
		p.particleLoader,
		p.memoryService,
		p.boundarySource,
		decisions,
	)
}

func (p *remoteConfigProvider) AccessPointResolver() accesspoint.Resolver {
	return remoteruntime.NewAccessPointResolver(p.serverURL, p.apiToken, p.configCache)
}

func (p *remoteConfigProvider) BoundarySource() rest.BoundarySource {
	return p.boundarySource
}

func (p *remoteConfigProvider) Credentials() credential.Service {
	return p.credentials
}

func (p *remoteConfigProvider) APIKeyResolver() authz.APIKeyResolver {
	return remoteruntime.NewAPIKeyResolver(
		p.serverURL,
		p.apiToken,
	)
}

func (p *remoteConfigProvider) WebhookDestinationResolver() rest.WebhookDestinationResolver {
	return remoteruntime.NewWebhookDestinationResolver(
		p.serverURL,
		p.apiToken,
		p.configCache,
		p.db,
		p.artifacts,
		p.credentials,
		p.webhookRuntime,
		p.webhookLimiter,
	)
}

func (p *remoteConfigProvider) RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway, conversations *convruntime.ConversationStore) {
}

func (p *remoteConfigProvider) Close() {
	p.memoryService.Close()
}
