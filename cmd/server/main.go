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
	"slices"
	"syscall"
	"time"

	"github.com/codingconcepts/env"
	"github.com/tetratelabs/wazero"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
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
	remoteruntime "github.com/partite-ai/mesh/pkg/remotestore/runtime"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/retention"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/filetransfer"
	"github.com/partite-ai/modelg"
	prtruntime "github.com/partite-ai/particles/runtime"
	"github.com/partite-ai/wacogo"

	_ "modernc.org/sqlite" // Register the SQLite driver
)

type config struct {
	ServerPort        string `env:"SERVER_PORT" default:"8080"`
	CloudBaseUrl      string `env:"CLOUD_BASE_URL" default:"https://api.partite.ai"`
	CloudApiToken     string `env:"CLOUD_API_TOKEN" default:""`
	PublicBaseURL     string `env:"PUBLIC_BASE_URL" default:""`
	CloudApiKeyId     string `env:"CLOUD_API_KEY_ID" default:""`     // Deprecated: use CLOUD_API_TOKEN.
	CloudApiSecret    string `env:"CLOUD_API_KEY_SECRET" default:""` // Deprecated: use CLOUD_API_TOKEN.
	ConfigurationMode string `env:"CONFIGURATION_MODE" default:"cloud"`
	CloudTraceUpload  string `env:"CLOUD_TRACE_UPLOAD" default:"disabled"`
	DBUrl             string `env:"DB_URL" default:""`
	DBPoolSize        int    `env:"DB_POOL_SIZE" default:"10"`
	// BlobDir is the blob store: where content too large for the database is
	// kept, such as large assets, particle artifacts, webhook handler code and
	// skill files. It is the assets folder of the default data directory when
	// empty.
	BlobDir          string `env:"BLOB_DIR" default:""`
	McpQueueDBUrl    string `env:"MCP_QUEUE_DB_URL" default:""`
	CredentialsDBUrl string `env:"CREDENTIALS_DB_URL" default:""`
	// CredentialKeyProvider is where the key that seals stored credentials is
	// kept: keychain, the operating system's, or none, to store them unsealed.
	CredentialKeyProvider    string `env:"CREDENTIAL_KEY_PROVIDER" default:"keychain"`
	MemoryDBUrl              string `env:"MEMORY_DB_URL" default:""`
	MemoryExtractWorkers     int    `env:"MEMORY_EXTRACT_WORKERS" default:"4"`
	MemoryConsolidateWorkers int    `env:"MEMORY_CONSOLIDATE_WORKERS" default:"2"`
	MemoryEmbedWorkers       int    `env:"MEMORY_EMBED_WORKERS" default:"8"`
	ParticleBlobCacheDir     string `env:"PARTICLE_BLOB_CACHE_DIR" default:""`
	// ParticleBlobCacheMaxMiB is the most the artifact cache of a mesh
	// configured from the cloud holds, in MiB.
	ParticleBlobCacheMaxMiB int64 `env:"PARTICLE_BLOB_CACHE_MAX_MIB" default:"2048"`
	// WasmCompilationCacheDir is where the code particles and webhook
	// handlers compile to is kept between runs, in the default data directory
	// when empty.
	WasmCompilationCacheDir string        `env:"WASM_COMPILATION_CACHE_DIR" default:""`
	ParticleMemoryLimitMB   int           `env:"PARTICLE_MEMORY_LIMIT_MB" default:"16"`
	ParticleToolCallTimeout time.Duration `env:"PARTICLE_TOOL_CALL_TIMEOUT" default:"3s"`
	// WebhookHandlerCallTimeout bounds one webhook handler call, including
	// loading its script.
	WebhookHandlerCallTimeout time.Duration `env:"WEBHOOK_HANDLER_CALL_TIMEOUT" default:"1s"`
	// WebhookHandlerMemoryBudgetMB is how much memory the webhook handlers
	// running at once may have between them, each reserving one JavaScript
	// instance's memory. A request that finds no room waits a moment, and is
	// then answered 503.
	WebhookHandlerMemoryBudgetMB int `env:"WEBHOOK_HANDLER_MEMORY_BUDGET_MB" default:"1024"`
	// WebhookHandlerIdleInstances is how many JavaScript handler instances
	// are kept warm for reuse.
	WebhookHandlerIdleInstances int `env:"WEBHOOK_HANDLER_IDLE_INSTANCES" default:"4"`
	// WebhookHandlerIdleTimeout is how long an unused JavaScript handler
	// instance is kept.
	WebhookHandlerIdleTimeout time.Duration `env:"WEBHOOK_HANDLER_IDLE_TIMEOUT" default:"1m"`
	McpQueueDBPoolSize        int           `env:"MCP_QUEUE_DB_POOL_SIZE" default:"10"`
	// CloudConfigCacheTTL is how long a mesh with cloud config uses what the
	// cloud sent for its configuration before asking again. A change made in
	// the cloud reaches the mesh within about this long. Credentials are never
	// kept.
	CloudConfigCacheTTL time.Duration `env:"CLOUD_CONFIG_CACHE_TTL" default:"30s"`
	// CloudConfigStaleWhileRevalidate has a mesh with cloud config keep using
	// configuration older than CLOUD_CONFIG_CACHE_TTL while it asks the cloud
	// again in the background. Off, a request waits for the cloud's answer.
	CloudConfigStaleWhileRevalidate bool `env:"CLOUD_CONFIG_STALE_WHILE_REVALIDATE" default:"true"`
	// CloudConfigCacheDir is where a mesh with cloud config keeps what the
	// cloud sent for its configuration, to use when it restarts while the
	// cloud can't be reached. Empty uses the default data directory.
	CloudConfigCacheDir string `env:"CLOUD_CONFIG_CACHE_DIR" default:""`
	RequireAuth         bool   `env:"REQUIRE_AUTH" default:"false"`
	// CORSAllowedOrigins and AllowedHosts only matter while REQUIRE_AUTH is
	// off. Pages on loopback origins may always call the server, and loopback
	// names and IP addresses are always accepted as the Host.
	CORSAllowedOrigins []string `env:"CORS_ALLOWED_ORIGINS"`
	AllowedHosts       []string `env:"ALLOWED_HOSTS"`
	// McpTransportIdleTimeout is how long an open transport to an MCP server is
	// kept between uses. The environment variable keeps its old name so a
	// deployment setting it does not silently fall back to the default.
	McpTransportIdleTimeout time.Duration `env:"MCP_SESSION_CACHE_DURATION" default:"30m"`
	MaxIterationsPerRequest int           `env:"MAX_ITERATIONS_PER_REQUEST" default:"80"`
	MaxToolFailures         int           `env:"MAX_TOOL_FAILURES" default:"10"`
	MaxToolFailuresPerTool  int           `env:"MAX_TOOL_FAILURES_PER_TOOL" default:"3"`
	WorkItemWorkers         int           `env:"WORK_ITEM_WORKERS" default:"16"`
	FilestoreRootDir        string        `env:"FILESTORE_ROOT_DIR" default:""`
	DownloadLinkTTL         time.Duration `env:"WORKSPACE_DOWNLOAD_LINK_TTL" default:"2m"`
	// ConversationRetention is how long a conversation is kept after anything
	// was last added to it. TraceRetention is the same for a trace, which is
	// kept apart from its conversation. Unset keeps them forever.
	ConversationRetention time.Duration `env:"CONVERSATION_RETENTION"`
	TraceRetention        time.Duration `env:"TRACE_RETENTION"`
}

var version = "dev"

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("partite-mesh", version)
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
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
		if conf.CloudApiToken == "" && conf.CloudApiKeyId != "" && conf.CloudApiSecret != "" {
			log.Warn(ctx, "CLOUD_API_KEY_ID and CLOUD_API_KEY_SECRET are deprecated; set CLOUD_API_TOKEN instead")
			conf.CloudApiToken = authz.FormatAPIKeyToken(conf.CloudApiKeyId, conf.CloudApiSecret)
		}
		if conf.CloudApiToken == "" {
			return fmt.Errorf("CLOUD_API_TOKEN environment variable must be set when using cloud configuration mode")
		}
	case "local":
		if conf.CloudTraceUpload != "disabled" {
			return fmt.Errorf("CLOUD_TRACE_UPLOAD must be disabled when using local configuration mode")
		}
	default:
		return fmt.Errorf("invalid CONFIGURATION_MODE: %s, must be one of: cloud, local", conf.ConfigurationMode)
	}
	switch conf.CloudTraceUpload {
	case "automatic", "manual", "disabled":
	default:
		return fmt.Errorf("invalid CLOUD_TRACE_UPLOAD: %s, must be one of: automatic, manual, disabled", conf.CloudTraceUpload)
	}
	if _, set := os.LookupEnv("CLOUD_TRACING_ENABLED"); set {
		return fmt.Errorf("CLOUD_TRACING_ENABLED was replaced by CLOUD_TRACE_UPLOAD (automatic, manual or disabled); unset it and set CLOUD_TRACE_UPLOAD")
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

	if conf.CredentialsDBUrl == "" {
		credentialsDBURL, err := getDefaultDBURL("credentials.db")
		if err != nil {
			return fmt.Errorf("failed to get default credentials database URL: %w", err)
		}
		conf.CredentialsDBUrl = credentialsDBURL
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

	// The wacogo engine compiles the embedded runtime WASM once; the
	// configuration provider's particle service runs every tool dispatch on it.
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

	// Compiled wasm is kept on disk, so a restart doesn't compile every module
	// again. A cache holds one engine, made with the features of the first
	// runtime to use it, so particles and webhook handlers, which enable
	// different features, each have their own. A cache whose directory can't
	// be used keeps compiled code in memory instead.
	wasmCacheDir := conf.WasmCompilationCacheDir
	if wasmCacheDir == "" {
		if wasmCacheDir, err = defaultDataDir("wasm"); err != nil {
			return err
		}
	}
	openCompilationCache := func(name string) wazero.CompilationCache {
		dir := filepath.Join(wasmCacheDir, name)
		cache, err := wazero.NewCompilationCacheWithDir(dir)
		if err != nil {
			log.Warn(ctx, "wasm compilation cache directory unavailable; keeping compiled code in memory", "dir", dir, "error", err)
			return wazero.NewCompilationCache()
		}
		return cache
	}
	particleCompilationCache := openCompilationCache("particles")
	defer particleCompilationCache.Close(ctx)
	webhookCompilationCache := openCompilationCache("webhooks")
	defer webhookCompilationCache.Close(ctx)

	wacogoEngine := wacogo.NewEngine(ctx, wacogo.WithRuntimeConfig(prtruntime.NewWasmConfig(wasmOpts).WithCompilationCache(particleCompilationCache)))
	defer wacogoEngine.Close(ctx)

	webhookRuntime, err := webhook.NewRuntime(ctx, webhook.RuntimeOptions{
		CallTimeout:               conf.WebhookHandlerCallTimeout,
		IdleScriptInstances:       conf.WebhookHandlerIdleInstances,
		IdleScriptInstanceTimeout: conf.WebhookHandlerIdleTimeout,
		CompilationCache:          webhookCompilationCache,
	})
	if err != nil {
		return fmt.Errorf("webhook runtime: %w", err)
	}
	defer webhookRuntime.Close(ctx)
	webhookLimiter := webhook.NewMemoryBudget(conf.WebhookHandlerMemoryBudgetMB)

	workspaceReg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		filestoreBackend,
	)

	var publicBaseURL *url.URL
	if conf.PublicBaseURL != "" {
		publicBaseURL, err = url.Parse(conf.PublicBaseURL)
		if err != nil {
			return fmt.Errorf("failed to parse PUBLIC_BASE_URL: %w", err)
		}
	}

	blobDir := conf.BlobDir
	if blobDir == "" {
		if blobDir, err = defaultDataDir("assets"); err != nil {
			return err
		}
	}
	blobBackend, err := file.New(blobDir)
	if err != nil {
		return err
	}
	defer blobBackend.Close()
	// transfers serves the URLs that blobs and workspace files are uploaded
	// to and downloaded from, when their stores can't make their own.
	transfers := transfer.NewService(transfer.NewMemGrantStore())
	transfers.Register(filetransfer.ContentStoreName, filetransfer.NewContentStore(txDB, workspaceReg))

	var configProvider configProvider
	if conf.ConfigurationMode == "local" {
		configProvider, err = newLocalConfigProvider(ctx, conf.DBUrl, txDB, conf.CredentialsDBUrl, conf.CredentialKeyProvider,
			wacogoEngine, conf.ParticleToolCallTimeout, webhookRuntime, webhookLimiter, workspaceReg, filestoreBackend,
			conf.DownloadLinkTTL, memorySettings, blobBackend, transfers)
	} else {
		configProvider, err = newRemoteConfigProvider(ctx, conf.CloudBaseUrl, conf.CloudApiToken,
			conf.ParticleBlobCacheDir, conf.ParticleBlobCacheMaxMiB<<20, txDB, wacogoEngine, conf.ParticleToolCallTimeout, webhookRuntime, webhookLimiter, filestoreBackend,
			memorySettings, conf.CloudConfigCacheTTL, conf.CloudConfigStaleWhileRevalidate, conf.CloudConfigCacheDir)
	}
	if err != nil {
		return err
	}
	defer configProvider.Close()

	memoryService := configProvider.MemoryService()

	// This process holds its memory on its own, so it plans its own stores.
	// The engine only runs work that something planned.
	memoryPlanner := memory.NewPlanner(memoryService)
	memoryPlanner.Start(ctx)
	defer memoryPlanner.Close()

	// Assets of up to 64 KiB are kept in the database, and larger ones in
	// files.
	// Content of up to 64 KiB is kept in the database, and larger content in
	// files.
	conversationBlobs := blob.NewStore(txDB, conversation.NewBlobQueries(txDB), blobBackend, 64<<10, transfers, conversation.BlobContentStoreName)
	transfers.Register(conversation.BlobContentStoreName, blob.NewContentStore(conversationBlobs))
	assetStore := convruntime.NewAssetStore(txDB, conversationBlobs)
	// The turns of a conversation are recorded into the memory stores its mesh
	// has attached, as each turn is written.
	convoStore := convruntime.NewConversationStore(txDB, txp.ChangeNotifier(), assetStore,
		convruntime.WithRecorder(memoryService.Recorder()),
	)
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

	// Every mesh records its traces here. One with cloud config also queues
	// them to be sent to the cloud: each row as it is written when it uploads
	// automatically, or when asked to when it uploads manually.
	uploadTraces := conf.ConfigurationMode == "cloud" && conf.CloudTraceUpload != "disabled"
	traceProvider := trace.NewDBProvider(txDB, uploadTraces && conf.CloudTraceUpload == "automatic")
	ctx = trace.WithProvider(ctx, traceProvider)
	if uploadTraces {
		if conf.CloudTraceUpload == "automatic" {
			// Rows recorded before the mesh uploaded automatically are queued
			// before any request runs, so a row queued from now on never
			// refers to one that isn't.
			_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				_, _, err := trace.QueueUploads(ctx, txDB, nil)
				return struct{}{}, err
			})
			if err != nil {
				return fmt.Errorf("failed to queue the traces recorded before: %w", err)
			}
		}
		traceBaseURL, err := url.Parse(conf.CloudBaseUrl)
		if err != nil {
			return fmt.Errorf("failed to parse CLOUD_BASE_URL for trace: %w", err)
		}
		uploadClient := remoteruntime.NewTraceUploadClient(traceBaseURL.JoinPath("/remotestore/trace/"), conf.CloudApiToken)
		go trace.NewUploader(txDB, txp.ChangeNotifier(), uploadClient).Run(ctx)
	}

	mcpGateway := mcp.NewGateway(
		mcpConnectionStore,
		mcp.NewConnectionPool(conf.McpTransportIdleTimeout),
		assetStore,
	)

	// Boundary decisions are kept with the conversations they were made for.
	boundaries := configProvider.BoundarySource()
	decisions := convruntime.NewBoundaryDecisionStore(txDB)
	meshProvider := configProvider.MeshProvider(ctx, mcpGateway, convoStore.Checkpointer(), convoStore.WorkItemDispatcher(), nil, conf.MaxIterationsPerRequest, conf.MaxToolFailures, conf.MaxToolFailuresPerTool, decisions)
	conversationMeshes := &conversationMeshProvider{
		meshProvider: meshProvider,
		convStore:    convoStore,
	}
	asyncDeliveryHandler := mcp.NewAsyncDeliveryHandler(
		txDB,
		mcpQueueDB,
		mcpRequestStore,
		conversationMeshes,
	)
	defer asyncDeliveryHandler.Close()

	// Runs the work the meshes schedule: each call to a model or a tool.
	go newWorkItemWorker(txDB, convoStore.WorkItems(), convoStore, conversationMeshes, txp.ChangeNotifier(), conf.WorkItemWorkers).Run(ctx)

	// Conversations are kept here in either configuration mode, and so are
	// traces in local mode.
	go retention.NewWorker(txDB, convoStore, conf.ConversationRetention, conf.TraceRetention).Run(ctx)
	go retention.NewBlobCleanup(txDB, conversation.NewBlobQueries(txDB), blobBackend).Run(ctx)
	go retention.NewPendingBlobSweep(blobBackend).Run(ctx)
	go retention.NewConversationCleanup(txDB, filestoreBackend).Run(ctx)

	var scopeChecker authz.ScopeChecker

	if conf.RequireAuth {
		scopeChecker = &authz.ContextScopeChecker{}
	} else {
		scopeChecker = &authz.AllowAllScopeChecker{}
	}

	// The API's own routes take an API key. Routes that check credentials of
	// their own, or need none, are registered without the API key middleware.
	apiKeyResolver := configProvider.APIKeyResolver()
	mux := http.NewServeMux()
	// The upload and download URLs carry their own authorization.
	transfers.Mount(mux)
	mcpQueueProvider.RegisterMcpQueueAPIs(mux, mcpTxp.ChangeNotifier())
	configProvider.RegisterConfigAPIs(mux, scopeChecker, mcpConnectionStore, mcpGateway, convoStore)

	runtimeAPI := rest.NewConversationAPI(txDB, meshProvider, convoStore, assetStore, boundaries, decisions)
	notificationChannelAPI := rest.NewNotificationChannelAPI(txDB, txp.ChangeNotifier())
	webhookDestResolver := configProvider.WebhookDestinationResolver()

	webhookAPI := rest.NewWebhooksAPI(
		webhookDestResolver,
		meshProvider,
		convoStore,
	)

	conversationsAPI := authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		runtimeAPI,
	))
	// POST /conversations has no trailing slash, which the subtree pattern
	// alone would redirect.
	mux.Handle("/conversations", conversationsAPI)
	mux.Handle("/conversations/", conversationsAPI)
	aguiAPI := rest.NewAGUIAPI(txDB, meshProvider, convoStore, boundaries, decisions)
	mux.Handle("/agui/", authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		aguiAPI,
	)))
	mcpAPI := rest.NewMCPAPI(txDB, meshProvider, convoStore, boundaries, decisions)
	mux.Handle("/mcp/meshes/", authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		mcpAPI,
	)))
	mux.Handle("/mcp/routes/", authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		mcpAPI,
	)))
	mux.Handle("/notification-channels/", authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshConverse,
		scopeChecker,
		notificationChannelAPI,
	)))
	mux.Handle("/traces/upload", authz.APIKeysMiddleware(apiKeyResolver, authz.RequireScopeMiddleware(
		authz.ScopeMeshTrace,
		scopeChecker,
		rest.NewTraceUploadAPI(txDB, uploadTraces),
	)))

	// Callers through an access point sign in with a token the access point
	// checks itself, so the APIs they reach need no scope or API key. The API
	// key middleware would take a client's basic auth at the token endpoint for
	// an API key.
	accessPointAPI := http.NewServeMux()
	accessPointAPI.Handle("/conversations", runtimeAPI)
	accessPointAPI.Handle("/conversations/", runtimeAPI)
	accessPointAPI.Handle("/mcp/meshes/", mcpAPI)
	accessPointAPI.Handle("/mcp/routes/", mcpAPI)
	accessPointAPI.Handle("/agui/", aguiAPI)
	credentials := configProvider.Credentials()
	accessPointResolver := configProvider.AccessPointResolver()
	accesspoint.NewResourceServer(
		accessPointResolver,
		accesspoint.NewVerifier(&http.Client{Timeout: 10 * time.Second}, credentials),
		accessPointAPI,
	).Register(mux)
	accesspoint.NewAuthorizationServer(accessPointResolver, credentials).Register(mux)
	// A webhook's sender's Authorization header is the handler's to check.
	mux.Handle("/webhooks/", webhookAPI)
	var rootHandler http.Handler = mux

	if conf.RequireAuth {
		rootHandler = middleware.CORS([]string{"*"})(rootHandler)
	} else {
		// Without auth any page the user visits could drive the server, so
		// only pages on allowed origins may.
		allowedOrigins := append(slices.Clone(middleware.LoopbackOrigins), conf.CORSAllowedOrigins...)
		allowedHosts := conf.AllowedHosts
		if publicBaseURL != nil {
			allowedOrigins = append(allowedOrigins, publicBaseURL.Scheme+"://"+publicBaseURL.Host)
			allowedHosts = append(allowedHosts, publicBaseURL.Hostname())
		}
		rootHandler = middleware.CORS(allowedOrigins)(rootHandler)
		rootHandler = middleware.RefuseOtherSites(allowedOrigins, allowedHosts)(rootHandler)
	}

	rootHandler = middleware.Logger(logger)(rootHandler)
	rootHandler = baseurl.BaseURLMiddleware(publicBaseURL, rootHandler)

	rootHandler = middleware.TraceProvider(traceProvider)(rootHandler)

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
		IdleTimeout:       idleTimeout,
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
		// Requests in flight get shutdownTimeout to finish, and the
		// connections still open after it are closed.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); errors.Is(err, context.DeadlineExceeded) {
			log.Warn(ctx, "requests still in flight at shutdown were cut off", "timeout", shutdownTimeout)
			return srv.Close()
		} else if err != nil {
			return err
		}
	case err := <-errChan:
		return err
	}

	return nil
}

// idleTimeout closes a keep-alive connection no request has used for that
// long. It is longer than the load balancer's 60 seconds, so the balancer
// never sends a request on a connection the server is closing. Requests have
// no read timeout, since streams and uploads run as long as they need.
const idleTimeout = 75 * time.Second

// shutdownTimeout is how long requests in flight get to finish once the
// server is told to stop. It is inside the 30 seconds ECS waits after SIGTERM
// before it kills the process.
const shutdownTimeout = 25 * time.Second

type hasErrorMessage interface {
	error
	ErrorMessage() string
}
