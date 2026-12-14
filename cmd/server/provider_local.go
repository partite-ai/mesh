package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
	mcpqruntime "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/graph"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/retention"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/cleanup"
	"github.com/partite-ai/mesh/pkg/workspace/filetransfer"
	"github.com/partite-ai/watigo"
)

type localMcpQueueProvider struct {
	db                *tx.DB
	requestStore      mcp.QueueRequestStore
	relaySessionStore mcp.RelaySessionStore
	tunnelStores      func() (mcp.SubscriptionStore, mcp.TunnelKeyStore)
}

func (p *localMcpQueueProvider) McpRequestStore(changeNotifier changenotifier.ChangeNotifier) mcp.QueueRequestStore {
	if p.requestStore != nil {
		return p.requestStore
	}
	dbMcpRequestStore := mcpqruntime.NewMcpRequestStore(p.db, changeNotifier, mcpqdb.NewMcpQueueRequestQueries(p.db))
	p.requestStore = dbMcpRequestStore
	return dbMcpRequestStore
}

func (p *localMcpQueueProvider) RelaySessionStore() mcp.RelaySessionStore {
	if p.relaySessionStore != nil {
		return p.relaySessionStore
	}
	store := mcp.NewMemRelaySessionStore(0)
	p.relaySessionStore = store
	return store
}

func (p *localMcpQueueProvider) RegisterMcpQueueAPIs(mux *http.ServeMux, changeNotifier changenotifier.ChangeNotifier) {
	mcpRequestStore := p.McpRequestStore(changeNotifier)
	sessionStore := p.RelaySessionStore()
	subscriptionStore, keyStore := p.tunnelStores()

	mux.Handle("/mcp/tunnel/", mcp.NewMcpTunnelEndpoints(mcpRequestStore, sessionStore, subscriptionStore, keyStore))
}

type localConfigProvider struct {
	db                 *tx.DB
	credentials        credential.Service
	closeCredentials   func()
	oauthExchangeStore *oauth.MemExchangeStore
	particleService    *particle.Service
	// particleRunner runs particles in this process, for agents' calls and
	// the ones an operator asks for.
	particleRunner    *particle.InProcessRunner
	webhookRuntime    *webhook.Runtime
	webhookLimiter    webhook.Limiter
	workspaceRegistry *workspace.Registry
	downloadLinkTTL   time.Duration
	// transfers serves the upload and download URLs of workspace files and
	// blobs.
	transfers     *transfer.Service
	memoryService *memory.Service
	// blobs keeps the content of particle artifacts, webhook handler code
	// and skill files.
	blobs *blob.Store[configuration.BlobID]
}

// newLocalConfigProvider returns the provider of a mesh configured locally.
// It migrates the configuration database at dbURL and the credential database
// at credentialsDBURL.
func newLocalConfigProvider(
	ctx context.Context,
	dbURL string,
	db *tx.DB,
	credentialsDBURL string,
	credentialKeyProvider string,
	particleEngine *watigo.Engine,
	particleCacheDir string,
	particleMemoryLimit uint64,
	particleToolCallTimeout time.Duration,
	webhookRuntime *webhook.Runtime,
	webhookLimiter webhook.Limiter,
	workspaceRegistry *workspace.Registry,
	filestoreBackend filestore.Backend,
	downloadLinkTTL time.Duration,
	memorySettings memorySettings,
	blobBackend blob.Backend,
	transfers *transfer.Service,
) (_ *localConfigProvider, err error) {
	sealer, err := credentialSealer(credentialKeyProvider)
	if err != nil {
		return nil, err
	}
	if err := migrateLocalDatabases(dbURL, credentialsDBURL, sealer); err != nil {
		return nil, err
	}
	credentials, closeCredentials, err := openCredentials(credentialsDBURL, sealer)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			closeCredentials()
		}
	}()

	// Content of up to 64 KiB is kept in the database, and larger content in
	// files.
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), blobBackend, 64<<10, transfers, configuration.BlobContentStoreName)
	transfers.Register(configuration.BlobContentStoreName, blob.NewContentStore(blobs))
	particleService, err := particle.NewService(ctx, particle.ServiceConfig{
		Engine:      particleEngine,
		CacheDir:    particleCacheDir,
		MemoryLimit: particleMemoryLimit,
		Credentials: credentials,
		InstalledParticleMountsResolver: confruntime.NewLocalInstalledParticleMountsResolver(
			configuration.NewInstalledParticleQueries(db),
			configuration.NewInstalledParticleMountQueries(db),
			workspaceRegistry,
		),
		// The blob store is on local disk, so artifacts are read from it a
		// range at a time, with no cache.
		Loader: confruntime.NewLocalParticleLoader(
			configuration.NewInstalledParticleQueries(db),
			configuration.NewParticleArtifactQueries(db),
			blobs,
			nil,
		),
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

	memoryService, err := memorySettings.openMemory(ctx, confruntime.NewMemoryConfiguration(db, credentials))
	if err != nil {
		return nil, err
	}

	runLocalSweeps(ctx, db, credentials, filestoreBackend, blobBackend)

	return &localConfigProvider{
		db:                db,
		credentials:       credentials,
		closeCredentials:  closeCredentials,
		particleService:   particleService,
		particleRunner:    particle.NewInProcessRunner(db),
		webhookRuntime:    webhookRuntime,
		webhookLimiter:    webhookLimiter,
		workspaceRegistry: workspaceRegistry,
		downloadLinkTTL:   downloadLinkTTL,
		transfers:         transfers,
		memoryService:     memoryService,
		blobs:             blobs,
	}, nil
}

// runLocalSweeps starts the background work a locally configured mesh does
// for itself; in cloud mode the control plane does it.
func runLocalSweeps(ctx context.Context, db *tx.DB, credentials credential.Service, filestoreBackend filestore.Backend, blobBackend blob.Backend) {
	// Background drain for deleted workspaces. Deletion enqueues a
	// row in workspace_pending_delete and removes the metadata row;
	// the worker purges the KV namespace + fs subtree on its own
	// cadence so file IO stays off the delete hotpath.
	cleanupWorker := cleanup.NewWorker(
		db,
		configuration.NewWorkspacePendingDeleteQueries(db),
		conversation.NewWorkspaceKVQueries(db),
		filestoreBackend,
		cleanup.Config{},
	)
	go cleanupWorker.Run(ctx)

	// Sweep orphan particle artifacts every 5 minutes. Artifacts older
	// than 1 hour that nothing references are deleted. The 1-hour grace
	// prevents race-deleting an artifact that's mid-upload but not yet
	// attached. Cloud mode does this sweep on the control plane, not here.
	go func() {
		artifacts := configuration.NewParticleArtifactQueries(db)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cutoff := time.Now().Add(-1 * time.Hour)
				deleted, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) ([]configuration.ParticleArtifactID, error) {
					return artifacts.DeleteOrphanParticleArtifactsOlderThan(ctx, cutoff)
				})
				if err != nil {
					log.Error(ctx, "particle artifact GC sweep failed", "error", err)
				} else if len(deleted) > 0 {
					log.Info(ctx, "deleted orphan particle artifacts", "count", len(deleted))
				}
			}
		}
	}()

	// Deleting an artifact or a skill file queues the content of its blob,
	// and this deletes it from the blob store.
	go retention.NewBlobCleanup(db, configuration.NewBlobQueries(db), blobBackend).Run(ctx)

	// Discard tunnel keys and access point client secrets nothing claimed. Each
	// is made the moment an operator asks for one, so its secret can be shown
	// then; if the page is abandoned it is never attached, and this removes it.
	go func() {
		tunnelStore := confruntime.NewMcpTunnelStore(db)
		accessPoints := confruntime.NewAccessPointResolver(db)
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := tunnelStore.DiscardUnattachedTunnelKeys(ctx); err != nil {
					log.Error(ctx, "unattached tunnel key sweep failed", "error", err)
				}
				if err := accessPoints.DiscardUnattachedClientSecrets(ctx); err != nil {
					log.Error(ctx, "unattached access point client secret sweep failed", "error", err)
				}
			}
		}
	}()

	// Give signing key sets a new key when theirs is due, and drop replaced
	// keys once every token they signed has expired.
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				keys, err := credentials.ListSigningKeySets(ctx)
				if err != nil {
					log.Error(ctx, "signing key sweep failed", "error", err)
					continue
				}
				for _, key := range keys {
					if err := credentials.RefreshSigningKeys(ctx, key); err != nil {
						log.Error(ctx, "failed to refresh signing keys", "owner_kind", key.Owner.Kind, "owner_id", key.Owner.ID, "error", err)
					}
				}
			}
		}
	}()
}

func (p *localConfigProvider) MemoryService() *memory.Service {
	return p.memoryService
}

func (p *localConfigProvider) McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore {
	return confruntime.NewMcpConnectionStore(
		p.db, p.credentials, mcpRequestStore,
		relaySessionStore,
		nil,
	)
}

// TunnelStores returns the subscription and credential stores a relay is
// authenticated and routed by.
func (p *localConfigProvider) TunnelStores() (mcp.SubscriptionStore, mcp.TunnelKeyStore) {
	store := confruntime.NewMcpTunnelStore(p.db)
	return store, store
}

// oauthCallbackPath is where the shared OAuth callback handler is mounted. The
// authorization-code flow sends it as its redirect_uri, so the two must agree.
const oauthCallbackPath = "/oauth/callback"

func (p *localConfigProvider) MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int, maxToolFailures int, maxToolFailuresPerTool int, decisions boundary.DecisionRecorder) meshBuilder {
	return confruntime.NewMeshProvider(
		p.db,
		p.credentials,
		mcpGateway,
		checkpointer,
		dispatcher,
		eventHooks,
		maxIterations,
		maxToolFailures,
		maxToolFailuresPerTool,
		particle.NewToolExecutor(p.particleService, p.particleRunner),
		p.memoryService,
		decisions,
		p.blobs,
	)
}

func (p *localConfigProvider) AccessPointResolver() accesspoint.Resolver {
	return confruntime.NewAccessPointResolver(p.db)
}

func (p *localConfigProvider) BoundarySource() rest.BoundarySource {
	return confruntime.NewBoundarySource(p.db)
}

func (p *localConfigProvider) Credentials() credential.Service {
	return p.credentials
}

func (p *localConfigProvider) APIKeyResolver() authz.APIKeyResolver {
	apiKeyQueries := configuration.NewApiKeyQueries(p.db)
	apiKeyResolver := &apiKeyResolver{
		db:      p.db,
		queries: apiKeyQueries,
	}
	return apiKeyResolver
}

func (p *localConfigProvider) WebhookDestinationResolver() rest.WebhookDestinationResolver {
	webhookDestinationQueries := configuration.NewWebhookDestinationQueries(p.db)
	webhookHandlerQueries := configuration.NewWebhookHandlerQueries(p.db)
	webhookResolver := &webhookDestinationResolver{
		db:                 p.db,
		destinationQueries: webhookDestinationQueries,
		handlerQueries:     webhookHandlerQueries,
		artifactQueries:    configuration.NewWebhookHandlerArtifactQueries(p.db),
		callQueries:        configuration.NewWebhookHandlerCallQueries(p.db),
		blobs:              p.blobs,
		credentials:        p.credentials,
		webhookRuntime:     p.webhookRuntime,
		webhookLimiter:     p.webhookLimiter,
	}
	return webhookResolver
}

func (p *localConfigProvider) RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway, conversations *convruntime.ConversationStore) {
	oauthExchangeStore := oauth.NewMemExchangeStore()
	p.oauthExchangeStore = oauthExchangeStore

	// A local development server has no publicly reachable metadata document, so
	// it registers clients dynamically.
	oauthClient := mcp.NewOAuthClient(
		http.DefaultClient,
		oauthExchangeStore,
		nil,
	)

	resolver := graph.NewResolver(
		p.db,
		p.credentials,
		mcpConnectionStore,
		oauthClient,
		oauthExchangeStore,
		oauthCallbackPath, // baseurl middleware composes the absolute URL at request time
		mcpGateway,
		nil,
		p.particleService,
		p.particleRunner,
		p.webhookRuntime,
		p.workspaceRegistry,
		filetransfer.NewIssuer(p.transfers, p.downloadLinkTTL),
		p.memoryService,
		conversations,
		scopeChecker,
		p.blobs,
	)
	gqlSrv := handler.New(
		generated.NewExecutableSchema(generated.Config{
			Resolvers:  resolver,
			Directives: generated.DirectiveRoot{PreparedOperation: graph.PreparedOperationDirective(p.db, resolver.PrepareOperation)},
		}),
	)

	// There is no GET transport. Without auth, a page on another site can make
	// a browser send a GET with no Origin header, which RefuseOtherSites cannot
	// tell from a request of this machine's own.
	gqlSrv.AddTransport(transport.Options{})
	gqlSrv.AddTransport(transport.POST{})
	gqlSrv.AddTransport(transport.MultipartForm{})
	gqlSrv.SetQueryCache(lru.New[*ast.QueryDocument](1000))
	gqlSrv.Use(extension.Introspection{})
	gqlSrv.SetParserTokenLimit(graph.MaxQueryTokens)
	gqlSrv.Use(graph.OperationValueLimit{Limit: graph.MaxOperationValues})

	gqlSrv.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		gqe := graphql.DefaultErrorPresenter(ctx, err)
		var hem hasErrorMessage
		if errors.As(err, &hem) {
			gqe.Message = hem.ErrorMessage()
		}
		return gqe
	})

	// Authorize based on the operation type
	gqlSrv.AroundRootFields(func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
		switch graphql.GetOperationContext(ctx).Operation.Operation {
		case ast.Query, ast.Subscription:
			if !scopeChecker.CheckScope(ctx, authz.ScopeConfigurationRead, "") {
				graphql.AddError(ctx, gqlerror.Errorf("unauthorized: missing required scope %s", authz.ScopeConfigurationRead))
				return graphql.Null
			}
		case ast.Mutation:
			if !scopeChecker.CheckScope(ctx, authz.ScopeConfigurationWrite, "") {
				graphql.AddError(ctx, gqlerror.Errorf("unauthorized: missing required scope %s", authz.ScopeConfigurationWrite))
				return graphql.Null
			}
		}
		return next(ctx)
	})

	// A root field waits for a slot before it opens its transaction.
	gqlSrv.Use(graph.ConcurrentRootFieldLimit{Limit: graph.MaxConcurrentRootFields})

	gqlSrv.AroundRootFields(graph.RootFieldTransactions(p.db))

	// A caller who can neither read nor write configuration can do nothing
	// through GraphQL, so it is refused before its body is read: gqlgen reads
	// an upload of up to 32 MB before any root field checks a scope.
	mux.Handle("POST /graphql", authz.APIKeysMiddleware(p.APIKeyResolver(), graph.LimitRequestDuration(
		authz.RequireAnyScopeMiddleware(scopeChecker, []authz.Scope{authz.ScopeConfigurationRead, authz.ScopeConfigurationWrite},
			graph.LimitRequestBody(gqlSrv)))))
	mux.Handle("GET /playground", playground.Handler("GraphQL playground", "/graphql"))
	// The state in the URL is the callback's credential.
	mux.Handle(oauthCallbackPath, oauth.NewCallbackHandler(oauthExchangeStore, &http.Client{Timeout: 30 * time.Second}))
}

func (p *localConfigProvider) Close() {
	if p.oauthExchangeStore != nil {
		p.oauthExchangeStore.Close()
	}
	p.memoryService.Close()
	p.closeCredentials()
}
