package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/codingconcepts/env"
	"github.com/rs/cors"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	mcpqmigrations "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/migrations"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/filestore"
	filestoredisk "github.com/partite-ai/mesh/pkg/filestore/disk"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/middleware"
	"github.com/partite-ai/mesh/pkg/particle"
	remoteruntime "github.com/partite-ai/mesh/pkg/remotestore/runtime"
	"github.com/partite-ai/mesh/pkg/rest"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/cleanup"
	"github.com/partite-ai/modelg"
	prtruntime "github.com/partite-ai/particles/runtime"
	"github.com/partite-ai/wacogo"

	_ "modernc.org/sqlite" // Register the SQLite driver
)

type config struct {
	ServerPort               string        `env:"SERVER_PORT" default:"8080"`
	CloudBaseUrl             string        `env:"CLOUD_BASE_URL" default:"https://api.partite.ai"`
	CloudApiKeyId            string        `env:"CLOUD_API_KEY_ID" default:""`
	CloudApiSecret           string        `env:"CLOUD_API_KEY_SECRET" default:""`
	ConfigurationMode        string        `env:"CONFIGURATION_MODE" default:"cloud"`
	CloudTracingEnabled      bool          `env:"CLOUD_TRACING_ENABLED" default:"false"`
	DBUrl                    string        `env:"DB_URL" default:""`
	DBPoolSize               int           `env:"DB_POOL_SIZE" default:"10"`
	McpQueueDBUrl            string        `env:"MCP_QUEUE_DB_URL" default:""`
	MemoryDBUrl              string        `env:"MEMORY_DB_URL" default:""`
	MemoryExtractWorkers     int           `env:"MEMORY_EXTRACT_WORKERS" default:"4"`
	MemoryConsolidateWorkers int           `env:"MEMORY_CONSOLIDATE_WORKERS" default:"2"`
	MemoryEmbedWorkers       int           `env:"MEMORY_EMBED_WORKERS" default:"8"`
	ParticleBlobCacheDir     string        `env:"PARTICLE_BLOB_CACHE_DIR" default:""`
	ParticleMemoryLimitMB    int           `env:"PARTICLE_MEMORY_LIMIT_MB" default:"16"`
	ParticleToolCallTimeout  time.Duration `env:"PARTICLE_TOOL_CALL_TIMEOUT" default:"3s"`
	// WebhookHandlerCallTimeout bounds one webhook handler call, including
	// loading its script.
	WebhookHandlerCallTimeout time.Duration `env:"WEBHOOK_HANDLER_CALL_TIMEOUT" default:"10s"`
	// WebhookHandlerMemoryLimitMB caps the memory of an uploaded
	// wasm-component handler. JavaScript handlers get the fixed heap their
	// runtime is built with.
	WebhookHandlerMemoryLimitMB int `env:"WEBHOOK_HANDLER_MEMORY_LIMIT_MB" default:"64"`
	// WebhookHandlerIdleInstances is how many JavaScript handler instances
	// are kept warm for reuse.
	WebhookHandlerIdleInstances int `env:"WEBHOOK_HANDLER_IDLE_INSTANCES" default:"4"`
	// WebhookHandlerIdleTimeout is how long an unused JavaScript handler
	// instance is kept.
	WebhookHandlerIdleTimeout time.Duration `env:"WEBHOOK_HANDLER_IDLE_TIMEOUT" default:"1m"`
	McpQueueDBPoolSize        int           `env:"MCP_QUEUE_DB_POOL_SIZE" default:"10"`
	RequireAuth               bool          `env:"REQUIRE_AUTH" default:"false"`
	// McpTransportIdleTimeout is how long an open transport to an MCP server is
	// kept between uses. The environment variable keeps its old name so a
	// deployment setting it does not silently fall back to the default.
	McpTransportIdleTimeout time.Duration `env:"MCP_SESSION_CACHE_DURATION" default:"30m"`
	MaxIterationsPerRequest int           `env:"MAX_ITERATIONS_PER_REQUEST" default:"80"`
	WorkItemWorkers         int           `env:"WORK_ITEM_WORKERS" default:"16"`
	FilestoreRootDir        string        `env:"FILESTORE_ROOT_DIR" default:""`
	DownloadLinkTTL         time.Duration `env:"WORKSPACE_DOWNLOAD_LINK_TTL" default:"2m"`
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Kill, os.Interrupt)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprint(os.Stderr, err)
		os.Exit(1)
	}

	os.Exit(0)
}

func run(ctx context.Context) error {
	conf := config{}
	if err := env.Set(&conf); err != nil {
		return fmt.Errorf("failed to parse environment variables: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))

	ctx = log.WithLogger(ctx, logger)

	sqlite.RegisterStdlibFunctions()

	switch conf.ConfigurationMode {
	case "cloud":
		if conf.CloudApiKeyId == "" {
			return fmt.Errorf("CLOUD_API_KEY_ID environment variable must be set when using cloud configuration mode")
		}
		if conf.CloudApiSecret == "" {
			return fmt.Errorf("CLOUD_API_KEY_SECRET environment variable must be set when using cloud configuration mode")
		}
	case "local":
		// OK
	default:
		return fmt.Errorf("invalid CONFIGURATION_MODE: %s, must be one of: cloud, local", conf.ConfigurationMode)
	}

	if conf.DBUrl == "" {
		dbURL, err := getDefaultDBURL("mesh.db")
		if err != nil {
			return fmt.Errorf("failed to get default database URL: %w", err)
		}
		conf.DBUrl = dbURL
	}

	if conf.McpQueueDBUrl == "" {
		mcpQueueDBURL, err := getDefaultDBURL("mcpqueue.db")
		if err != nil {
			return fmt.Errorf("failed to get default MCP queue database URL: %w", err)
		}
		conf.McpQueueDBUrl = mcpQueueDBURL
	}

	if conf.MemoryDBUrl == "" {
		memoryDBURL, err := getDefaultDBURL("memory.db")
		if err != nil {
			return fmt.Errorf("failed to get default memory database URL: %w", err)
		}
		conf.MemoryDBUrl = memoryDBURL
	}

	err := func() error {
		mcpqSdb, err := sql.Open("sqlite", conf.McpQueueDBUrl)
		if err != nil {
			return fmt.Errorf("failed to open request database: %w", err)
		}
		defer mcpqSdb.Close()
		mcpqSdb.SetConnMaxIdleTime(-1)
		mcpqSdb.SetConnMaxLifetime(-1)
		mcpqSdb.SetMaxOpenConns(1)

		if err := mcpqmigrations.Migrate(mcpqSdb, "sqlite"); err != nil {
			return fmt.Errorf("failed to migrate MCP queue database: %w", err)
		}
		return nil
	}()
	if err != nil {
		return err
	}

	mcpQueuePool, err := sqlitex.NewPool(conf.McpQueueDBUrl, sqlitex.PoolOptions{
		PoolSize: conf.McpQueueDBPoolSize,
		PrepareConn: sqlite.InitConnection(
			sqlite.ConfigureConnection,
			sqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		return fmt.Errorf("failed to create SQLite connection pool for MCP queue: %w", err)
	}
	defer mcpQueuePool.Close()

	mcpTxp := sqlite.NewSqliteTXProvider(modelg.NewSqliteDB(mcpQueuePool))
	mcpQueueDB := tx.NewDB(mcpTxp)
	var mcpQueueProvider mcpQueueProvider = &localMcpQueueProvider{
		db: mcpQueueDB,
	}

	err = func() error {
		sdb, err := sql.Open("sqlite", conf.DBUrl)
		if err != nil {
			return fmt.Errorf("failed to open database: %w", err)
		}
		defer sdb.Close()

		if conf.ConfigurationMode == "local" {
			if err := confmigrations.Migrate(sdb, "sqlite"); err != nil {
				return fmt.Errorf("failed to migrate configuration database: %w", err)
			}
		}

		if err := convmigrations.Migrate(sdb, "sqlite"); err != nil {
			return fmt.Errorf("failed to migrate conversation database: %w", err)
		}

		if err := tracemigrations.Migrate(sdb, "sqlite"); err != nil {
			return fmt.Errorf("failed to migrate trace database: %w", err)
		}

		return nil
	}()
	if err != nil {
		return err
	}

	pool, err := sqlitex.NewPool(conf.DBUrl, sqlitex.PoolOptions{
		PoolSize: conf.DBPoolSize,
		PrepareConn: sqlite.InitConnection(
			sqlite.ConfigureConnection,
			sqlite.RegisterCustomFunctions,
		),
	})

	if err != nil {
		return fmt.Errorf("failed to create SQLite connection pool: %w", err)
	}
	defer pool.Close()

	txp := sqlite.NewSqliteTXProvider(
		modelg.NewErrorTranslatingTxDB(
			modelg.NewSqliteDB(pool),
			errors.DBErrorTranslator(func(tableName string) *modelg.ModelMetadata {
				if md := configuration.GetModelMetadataForTable(tableName); md != nil {
					return md
				}
				if md := conversation.GetModelMetadataForTable(tableName); md != nil {
					return md
				}
				return nil
			}),
		),
	)

	txDB := tx.NewDB(txp)

	memoryStore, err := openMemoryStore(ctx, conf.MemoryDBUrl)
	if err != nil {
		return err
	}
	defer memoryStore.Close()

	freed, err := memoryStore.ReleaseAllClaims(ctx)
	if err != nil {
		return fmt.Errorf("memory: free the claims of the process before this one: %w", err)
	}
	if freed > 0 {
		log.Info(ctx, "freed the memory work claimed by the process before this one", "jobs", freed)
	}

	memorySettings := memorySettings{
		store:              memoryStore,
		extractWorkers:     conf.MemoryExtractWorkers,
		consolidateWorkers: conf.MemoryConsolidateWorkers,
		embedWorkers:       conf.MemoryEmbedWorkers,
	}

	// Particle subsystem singletons. The wacogo engine compiles the embedded
	// runtime WASM once; the resulting *particle.Service is reused across
	// every tool dispatch. The KV store is conversation-scoped and always
	// local — conversations live on this mesh in both modes. Only the
	// credential store and the install/artifact lookups differ between
	// local and cloud modes.
	// Per-host wasm policy: cap each particle's linear memory and enable
	// hard CPU interruption so a tight wasm loop respects the per-call
	// context deadline (set in the executor). Without CloseOnContextDone,
	// wazero only checks for cancellation at host-call boundaries — a
	// pure-compute runaway never yields. The per-instruction overhead it
	// adds is the cost of trusting untrusted bundles.
	var filestoreBackend filestore.Backend
	if conf.FilestoreRootDir != "" {
		fb, err := filestoredisk.New(conf.FilestoreRootDir)
		if err != nil {
			return fmt.Errorf("filestore: %w", err)
		}
		defer fb.Close()
		filestoreBackend = fb
	}

	wasmOpts := prtruntime.WasmOptions{}
	if conf.ParticleMemoryLimitMB > 0 {
		const bytesPerPage = 64 * 1024
		pages := uint32((conf.ParticleMemoryLimitMB * 1024 * 1024) / bytesPerPage)
		wasmOpts.MemoryLimitPages = pages
	}
	if conf.ParticleToolCallTimeout > 0 {
		wasmOpts.CloseOnContextDone = true
	}
	wacogoEngine := wacogo.NewEngine(ctx, wacogo.WithRuntimeConfig(prtruntime.NewWasmConfig(wasmOpts)))
	defer wacogoEngine.Close(ctx)

	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{
		CallTimeout:               conf.WebhookHandlerCallTimeout,
		MemoryLimitMB:             conf.WebhookHandlerMemoryLimitMB,
		IdleScriptInstances:       conf.WebhookHandlerIdleInstances,
		IdleScriptInstanceTimeout: conf.WebhookHandlerIdleTimeout,
	})
	if err != nil {
		return fmt.Errorf("webhook runtime: %w", err)
	}
	defer webhookRuntime.Close(ctx)

	workspaceReg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		filestoreBackend,
	)

	var particleService *particle.Service
	var configProvider configProvider
	if conf.ConfigurationMode == "local" {
		particleCredBackend := confruntime.NewParticleCredentialBackend(
			configuration.NewParticleCredentialQueries(txDB),
			configuration.NewParticleCredentialSecretQueries(txDB),
		)
		particleLoader := confruntime.NewLocalParticleLoader(
			configuration.NewInstalledParticleQueries(txDB),
			configuration.NewParticleArtifactQueries(txDB),
		)
		mountsResolver := confruntime.NewLocalInstalledParticleMountsResolver(
			configuration.NewInstalledParticleQueries(txDB),
			configuration.NewInstalledParticleMountQueries(txDB),
			workspaceReg,
		)

		particleService, err = particle.NewService(ctx, particle.ServiceConfig{
			Engine:                          wacogoEngine,
			CredStoreFactory:                particleCredBackend,
			InstalledParticleMountsResolver: mountsResolver,
			Loader:                          particleLoader,
			ToolCallTimeout:                 conf.ParticleToolCallTimeout,
		})
		if err != nil {
			return fmt.Errorf("particle service: %w", err)
		}

		// Background drain for deleted workspaces. Deletion enqueues a
		// row in workspace_pending_delete and removes the metadata row;
		// the worker purges the KV namespace + fs subtree on its own
		// cadence so file IO stays off the delete hotpath.
		cleanupWorker := cleanup.NewWorker(
			txDB,
			configuration.NewWorkspacePendingDeleteQueries(txDB),
			conversation.NewWorkspaceKVQueries(txDB),
			filestoreBackend,
			cleanup.Config{},
		)
		go cleanupWorker.Run(ctx)

		// Sweep orphan particle artifacts every 5 minutes. Artifacts older
		// than 1 hour that nothing references are deleted. The 1-hour grace
		// prevents race-deleting an artifact that's mid-upload but not yet
		// attached. Cloud mode does this sweep on the control plane, not here.
		go func() {
			artifacts := configuration.NewParticleArtifactQueries(txDB)
			ticker := time.NewTicker(5 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					cutoff := time.Now().Add(-1 * time.Hour)
					_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
						return struct{}{}, artifacts.DeleteOrphanParticleArtifactsOlderThan(ctx, cutoff)
					})
					if err != nil {
						log.Error(ctx, "particle artifact GC sweep failed", "error", err)
					}
				}
			}
		}()

		// Discard tunnel keys nothing claimed. A key is minted the moment an
		// operator asks for one, so its secret can be shown then; if the page is
		// abandoned the key is never attached to a subscription and this removes it.
		go func() {
			tunnelStore := confruntime.NewMcpTunnelStore(txDB)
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
				}
			}
		}()

		configProvider, err = newLocalConfigProvider(ctx, txDB, particleService, webhookRuntime,
			workspaceReg, conf.DownloadLinkTTL, memorySettings)
		if err != nil {
			return err
		}
	} else {
		var baseURL *url.URL
		baseURL, err = url.Parse(conf.CloudBaseUrl)
		if err != nil {
			return fmt.Errorf("failed to parse CLOUD_BASE_URL: %w", err)
		}
		baseURL = baseURL.JoinPath("/remotestore/configuration/")

		cacheDir := conf.ParticleBlobCacheDir
		if cacheDir == "" {
			cacheDir, err = defaultDataDir(filepath.Join("particles", "blobs"))
			if err != nil {
				return fmt.Errorf("default particle blob cache dir: %w", err)
			}
		}
		var blobCache remoteruntime.BlobCache
		if disk, err := remoteruntime.NewDiskBlobCache(cacheDir); err != nil {
			// Cache is best-effort; log and continue without it so a
			// read-only filesystem doesn't break tool dispatch.
			log.Warn(ctx, "particle blob cache unavailable; running uncached", "dir", cacheDir, "error", err)
		} else {
			blobCache = disk
		}

		particleCredBackend := remoteruntime.NewParticleCredentialBackend(baseURL, conf.CloudApiKeyId, conf.CloudApiSecret)
		particleLoader := remoteruntime.NewRemoteParticleLoader(baseURL, conf.CloudApiKeyId, conf.CloudApiSecret, blobCache)
		// Workspace configuration lives in the cloud; the data stays on
		// this mesh.
		mountsResolver := remoteruntime.NewRemoteInstalledParticleMountsResolver(baseURL, conf.CloudApiKeyId, conf.CloudApiSecret,
			filestoreBackend, conversation.NewWorkspaceKVQueries(txDB))

		particleService, err = particle.NewService(ctx, particle.ServiceConfig{
			Engine:                          wacogoEngine,
			CredStoreFactory:                particleCredBackend,
			InstalledParticleMountsResolver: mountsResolver,
			Loader:                          particleLoader,
			ToolCallTimeout:                 conf.ParticleToolCallTimeout,
		})
		if err != nil {
			return fmt.Errorf("particle service: %w", err)
		}

		configProvider, err = newRemoteConfigProvider(ctx, txDB, baseURL,
			conf.CloudApiKeyId, conf.CloudApiSecret,
			particleService, particleLoader, webhookRuntime, blobCache, memorySettings)
		if err != nil {
			return err
		}
	}
	defer particleService.Close(ctx)
	defer configProvider.Close()

	memoryService := configProvider.MemoryService()

	// This process holds its memory on its own, so it plans its own stores.
	// The engine only runs work that something planned.
	memoryPlanner := memory.NewPlanner(memoryService)
	memoryPlanner.Start(ctx)
	defer memoryPlanner.Close()

	// The turns of a conversation are recorded into the memory stores its mesh
	// has attached, as each turn is written.
	convoStore := convruntime.NewConversationStore(txDB, txp.ChangeNotifier(),
		convruntime.WithRecorder(memoryService.Recorder()),
	)
	assetStore := convruntime.NewAssetStore(txDB)
	mcpRequestStore := mcpQueueProvider.McpRequestStore(mcpTxp.ChangeNotifier())
	relaySessionStore := mcpQueueProvider.RelaySessionStore()
	mcpConnectionStore := configProvider.McpConnectionStore(mcpRequestStore, relaySessionStore)
	if local, ok := mcpQueueProvider.(*localMcpQueueProvider); ok {
		local.tunnelStores = configProvider.TunnelStores
	}

	// Fails tool calls pinned to a definition no relay now serving offers.
	//
	// The queue is runtime and belongs to this engine whichever configuration mode
	// it runs in, so the sweep over it runs here. Subscriptions are configuration
	// and come from wherever that lives. One process serves this queue, so
	// scheduling is a ticker and there is nobody to coordinate with.
	tunnelSubscriptions, _ := configProvider.TunnelStores()
	go runTunnelSweeps(ctx, mcp.NewTunnelSweeper(
		mcpRequestStore,
		tunnelSubscriptions,
		relaySessionStore,
	))

	// Tracing wiring:
	//   - local mode always traces against the local trace store.
	//   - cloud mode opts in via CLOUD_TRACING_ENABLED; when on, trace
	//     operations forward over HTTP to the cloud where a dbTraceProvider
	//     writes into the org-scoped Postgres trace tables.
	//   - cloud mode with tracing disabled leaves no provider in ctx, so
	//     trace.* free functions are no-ops.
	var traceProvider trace.Provider
	switch {
	case conf.ConfigurationMode == "local":
		traceProvider = trace.NewDBProvider(txDB)
	case conf.ConfigurationMode == "cloud" && conf.CloudTracingEnabled:
		traceBaseURL, err := url.Parse(conf.CloudBaseUrl)
		if err != nil {
			return fmt.Errorf("failed to parse CLOUD_BASE_URL for trace: %w", err)
		}
		traceBaseURL = traceBaseURL.JoinPath("/remotestore/trace/")
		traceRemote := remoteruntime.NewTraceRemoteClient(traceBaseURL, conf.CloudApiKeyId, conf.CloudApiSecret)
		traceProvider = trace.NewRemoteProvider(traceRemote)
	}
	if traceProvider != nil {
		ctx = trace.WithProvider(ctx, traceProvider)
	}

	mcpGateway := mcp.NewGateway(
		mcpConnectionStore,
		mcp.NewConnectionPool(conf.McpTransportIdleTimeout),
		assetStore,
	)

	meshProvider := configProvider.MeshProvider(ctx, mcpGateway, convoStore.Checkpointer(), convoStore.WorkItemDispatcher(), nil, conf.MaxIterationsPerRequest)
	conversationMeshes := &conversationMeshProvider{
		meshProvider: meshProvider,
		convStore:    convoStore,
	}
	asyncDeliveryHandler := mcp.NewAsyncDeliveryHandler(
		txDB,
		mcpQueueDB,
		mcpRequestStore,
		conversationMeshes,
		mcpGateway,
	)
	defer asyncDeliveryHandler.Close()

	// Runs the work the meshes schedule: each call to a model or a tool.
	go newWorkItemWorker(txDB, convoStore.WorkItems(), conversationMeshes, txp.ChangeNotifier(), conf.WorkItemWorkers).Run(ctx)

	var scopeChecker authz.ScopeChecker

	if conf.RequireAuth {
		scopeChecker = &authz.ContextScopeChecker{}
	} else {
		scopeChecker = &authz.AllowAllScopeChecker{}
	}

	mux := http.NewServeMux()

	mcpQueueProvider.RegisterMcpQueueAPIs(mux, scopeChecker, mcpTxp.ChangeNotifier())
	configProvider.RegisterConfigAPIs(mux, scopeChecker, mcpConnectionStore, mcpGateway)

	runtimeAPI := rest.NewConversationAPI(txDB, meshProvider, convoStore, assetStore, conversation.NewConversationQueries(txDB))
	notificationChannelAPI := rest.NewNotificationChannelAPI(txDB, txp.ChangeNotifier())
	webhookDestResolver := configProvider.WebhookDestinationResolver()

	webhookAPI := rest.NewWebhooksAPI(
		webhookDestResolver,
		meshProvider,
		convoStore,
	)

	mux.Handle("/conversations/", authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		runtimeAPI,
	))
	mux.Handle("/agui/", authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		rest.NewAGUIAPI(txDB, meshProvider, convoStore),
	))
	mux.Handle("/notification-channels/", authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		notificationChannelAPI,
	))
	mux.Handle("/webhooks/", webhookAPI)

	apiKeyResolver := configProvider.APIKeyResolver()
	rootHandler := authz.APIKeysMiddleware(
		apiKeyResolver,
		mux,
	)

	// Add CORS support
	rootHandler = cors.New(cors.Options{
		AllowedOrigins:   []string{"*"}, // Allow all origins, adjust as needed
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	}).Handler(rootHandler)

	rootHandler = middleware.Logger(logger)(rootHandler)

	if traceProvider != nil {
		rootHandler = middleware.TraceProvider(traceProvider)(rootHandler)
	}

	if err := serve(ctx, conf.ServerPort, rootHandler); err != nil {
		return fmt.Errorf("failed to serve: %w", err)
	}

	return nil
}

// tunnelSweepInterval is how often stranded tool calls are looked for.
const tunnelSweepInterval = 30 * time.Second

func runTunnelSweeps(ctx context.Context, sweeper *mcp.TunnelSweeper) {
	ticker := time.NewTicker(tunnelSweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := sweeper.Sweep(ctx); err != nil && ctx.Err() == nil {
			log.Error(ctx, "failed to sweep stalled tool calls", "error", err)
		}
	}
}

func serve(ctx context.Context, port string, handler http.Handler) error {
	listener, err := net.Listen("tcp", fmt.Sprintf(":%s", port))
	if err != nil {
		return err
	}

	srv := http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 30 * time.Second,
		BaseContext: func(l net.Listener) context.Context {
			return ctx
		},
	}

	errChan := make(chan error, 1)
	go func() {
		if err := srv.Serve(listener); err != nil {
			errChan <- err
		}
	}()

	select {
	case <-ctx.Done():
		if err := srv.Shutdown(context.Background()); err != nil {
			return err
		}
	case err := <-errChan:
		return err
	}

	return nil
}

type hasErrorMessage interface {
	error
	ErrorMessage() string
}
