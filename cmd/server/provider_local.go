package main

import (
	"context"
	"errors"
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

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	mcpqruntime "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	fsdownload "github.com/partite-ai/mesh/pkg/filestore/download"
	"github.com/partite-ai/mesh/pkg/graph"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/download"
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
	dbMcpRequestStore := mcpqruntime.NewMcpRequestStore(p.db, changeNotifier)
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

func (p *localMcpQueueProvider) RegisterMcpQueueAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, changeNotifier changenotifier.ChangeNotifier) {
	mcpRequestStore := p.McpRequestStore(changeNotifier)
	sessionStore := p.RelaySessionStore()
	subscriptionStore, keyStore := p.tunnelStores()

	// The relay-facing endpoints authenticate with a tunnel key rather than an API
	// key scope, so they are not behind the scope checker.
	mux.Handle("/mcp/tunnel/", mcp.NewMcpTunnelEndpoints(mcpRequestStore, sessionStore, subscriptionStore, keyStore))
}

type localConfigProvider struct {
	db                 *tx.DB
	oauthExchangeStore *oauth.MemExchangeStore
	particleService    *particle.Service
	webhookRuntime     *webhook.Runtime
	workspaceRegistry  *workspace.Registry
	downloadLinkTTL    time.Duration
	memoryService      *memory.Service
}

func newLocalConfigProvider(
	ctx context.Context,
	db *tx.DB,
	particleService *particle.Service,
	webhookRuntime *webhook.Runtime,
	workspaceRegistry *workspace.Registry,
	downloadLinkTTL time.Duration,
	memorySettings memorySettings,
) (*localConfigProvider, error) {
	held, err := memorySettings.openMemory(ctx, confruntime.NewMemoryConfiguration(db))
	if err != nil {
		return nil, err
	}
	return &localConfigProvider{
		db:                db,
		particleService:   particleService,
		webhookRuntime:    webhookRuntime,
		workspaceRegistry: workspaceRegistry,
		downloadLinkTTL:   downloadLinkTTL,
		memoryService:     held,
	}, nil
}

func (p *localConfigProvider) MemoryService() *memory.Service {
	return p.memoryService
}

func (p *localConfigProvider) McpConnectionStore(mcpRequestStore mcp.QueueRequestStore, relaySessionStore mcp.RelaySessionStore) mcp.ConnectionStore {
	return confruntime.NewMcpConnectionStore(
		p.db, mcpRequestStore,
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

func (p *localConfigProvider) MeshProvider(ctx context.Context, mcpGateway *mcp.Gateway, checkpointer mesh.Checkpointer, dispatcher mesh.Dispatcher, eventHooks []eventhooks.EventHook, maxIterations int) rest.MeshProvider {
	return confruntime.NewMeshProvider(
		p.db,
		mcpGateway,
		checkpointer,
		dispatcher,
		eventHooks,
		maxIterations,
		p.particleService,
		p.memoryService,
	)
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
		webhookRuntime:     p.webhookRuntime,
	}
	return webhookResolver
}

func (p *localConfigProvider) RegisterConfigAPIs(mux *http.ServeMux, scopeChecker authz.ScopeChecker, mcpConnectionStore mcp.ConnectionStore, mcpGateway *mcp.Gateway) {
	oauthExchangeStore := oauth.NewMemExchangeStore()
	p.oauthExchangeStore = oauthExchangeStore

	// A local development server has no publicly reachable metadata document, so
	// it registers clients dynamically.
	oauthClient := mcp.NewOAuthClient(
		http.DefaultClient,
		oauthExchangeStore,
		nil,
	)

	downloadGrants := download.NewMemGrantStore(p.db, p.workspaceRegistry)

	resolver := graph.NewResolver(
		p.db,
		mcpConnectionStore,
		oauthClient,
		oauthExchangeStore,
		oauthCallbackPath, // baseurl middleware composes the absolute URL at request time
		mcpGateway,
		nil,
		p.particleService,
		p.webhookRuntime,
		p.workspaceRegistry,
		download.NewIssuer(downloadGrants, p.downloadLinkTTL),
		p.memoryService,
	)
	gqlSrv := handler.New(
		generated.NewExecutableSchema(generated.Config{
			Resolvers: resolver,
		}),
	)

	gqlSrv.AddTransport(transport.Options{})
	gqlSrv.AddTransport(transport.GET{})
	gqlSrv.AddTransport(transport.POST{})
	gqlSrv.AddTransport(transport.MultipartForm{})
	gqlSrv.SetQueryCache(lru.New[*ast.QueryDocument](1000))
	gqlSrv.Use(extension.Introspection{})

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

	// Transaction per operation
	gqlSrv.AroundRootFields(func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
		ctx, commit, done, err := p.db.TransactionCtx(ctx, &tx.Opts{
			ReadOnly: graphql.GetOperationContext(ctx).Operation.Operation == ast.Query,
		})
		if err != nil {
			graphql.AddError(ctx, err)
			return graphql.Null
		}
		defer done()

		v := next(ctx)
		if graphql.GetErrors(ctx) != nil {
			return v
		}
		err = commit()
		if err != nil {
			graphql.AddError(ctx, err)
			return graphql.Null
		}
		return v
	})

	mux.Handle("GET /graphql", baseurl.BaseURLMiddleware(gqlSrv))
	mux.Handle("POST /graphql", baseurl.BaseURLMiddleware(gqlSrv))
	mux.Handle("GET /playground", playground.Handler("GraphQL playground", "/graphql"))
	mux.Handle(oauthCallbackPath, oauth.NewCallbackHandler(oauthExchangeStore, p.db))

	// Deliberately outside RequireScopeMiddleware: the download token in
	// the URL is the whole credential, because the process redeeming it
	// has no API key of its own.
	mux.Handle(fsdownload.NewHandler(downloadGrants))
}

func (p *localConfigProvider) Close() {
	if p.oauthExchangeStore != nil {
		p.oauthExchangeStore.Close()
	}
	p.memoryService.Close()
}
