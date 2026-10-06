package graph

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/download"
)

type Resolver struct {
	db                                              *tx.DB
	agentVersionQueries                             configuration.AgentVersionQueries
	agentQueries                                    configuration.AgentQueries
	inputQueries                                    configuration.InputQueries
	linkQueries                                     configuration.LinkQueries
	meshVersionQueries                              configuration.MeshVersionQueries
	meshQueries                                     configuration.MeshQueries
	inputResponseQueries                            configuration.InputResponseQueries
	linkResponseQueries                             configuration.LinkResponseQueries
	mcpConnectionQueries                            configuration.McpConnectionQueries
	mcpConnectionAgentAssociationQueries            configuration.McpConnectionAgentAssociationQueries
	mcpConnectionSubscriptionQueries                configuration.McpConnectionSubscriptionQueries
	mcpConnectionTunnelKeyQueries                   configuration.McpConnectionTunnelKeyQueries
	mcpTunnelStore                                  *confruntime.McpTunnelStore
	apiKeyQueries                                   configuration.ApiKeyQueries
	webhookDestinationQueries                       configuration.WebhookDestinationQueries
	webhookHandlerQueries                           configuration.WebhookHandlerQueries
	modelProviderQueries                            configuration.ModelProviderQueries
	modelProfileQueries                             configuration.ModelProfileQueries
	embeddingProfileQueries                         configuration.EmbeddingProfileQueries
	memoryStoreQueries                              configuration.MemoryStoreQueries
	memoryStoreScopeQueries                         configuration.MemoryStoreScopeQueries
	memoryInteractionProfileQueries                 configuration.MemoryInteractionProfileQueries
	memoryInteractionProfileAgentAssociationQueries configuration.MemoryInteractionProfileAgentAssociationQueries
	modelSetQueries                                 configuration.ModelSetQueries
	modelSetRuleQueries                             configuration.ModelSetRuleQueries
	routeQueries                                    configuration.RouteQueries
	traceQueries                                    trace.TraceQueries
	snapshotQueries                                 trace.TraceSnapshotQueries
	requestQueries                                  trace.TraceRequestQueries
	hopQueries                                      trace.TraceHopQueries
	messageQueries                                  trace.TraceMessageQueries
	modelTraceQueries                               trace.TraceModelQueries
	conversationResourceQueries                     conversation.ConversationResourceQueries
	conversationQueries                             conversation.ConversationQueries
	conversationRequestQueries                      conversation.ConversationRequestQueries
	requestOutputQueries                            conversation.ConversationRequestOutputQueries
	mcpConnectionStore                              mcp.ConnectionStore
	gateway                                         *mcp.Gateway
	mcpRoundTripper                                 http.RoundTripper
	oauthClient                                     *mcp.OAuthClient
	installedParticleQueries                        configuration.InstalledParticleQueries
	particleArtifactQueries                         configuration.ParticleArtifactQueries
	particleCredentialQueries                       configuration.ParticleCredentialQueries
	particleCredentialSecretQueries                 configuration.ParticleCredentialSecretQueries
	particleAgentAssociationQueries                 configuration.ParticleAgentAssociationQueries
	workspaceQueries                                configuration.WorkspaceQueries
	installedParticleMountQueries                   configuration.InstalledParticleMountQueries
	workspacePendingDeleteQueries                   configuration.WorkspacePendingDeleteQueries
	particleService                                 *particle.Service
	oauthExchangeStore                              oauth.ExchangeStore
	oauthCallbackURL                                string
	taskDefinitionQueries                           configuration.TaskDefinitionQueries
	taskAgentAssociationQueries                     configuration.TaskAgentAssociationQueries
	skillQueries                                    configuration.SkillQueries
	skillAgentAssociationQueries                    configuration.SkillAgentAssociationQueries
	skillFileQueries                                configuration.SkillFileQueries
	workspaceRegistry                               *workspace.Registry
	workspaceDownloads                              *download.Issuer
	memoryService                                   *memory.Service
}

func NewResolver(
	db *tx.DB,
	mcpConnectionStore mcp.ConnectionStore,
	oauthClient *mcp.OAuthClient,
	oauthExchangeStore oauth.ExchangeStore,
	oauthCallbackURL string,
	gateway *mcp.Gateway,
	mcpRoundTripper http.RoundTripper,
	particleService *particle.Service,
	workspaceRegistry *workspace.Registry,
	workspaceDownloads *download.Issuer,
	memoryService *memory.Service,
) *Resolver {

	agentVersionQueries := configuration.NewAgentVersionQueries(db)
	agentQueries := configuration.NewAgentQueries(db)
	inputQueries := configuration.NewInputQueries(db)
	linkQueries := configuration.NewLinkQueries(db)
	meshVersionQueries := configuration.NewMeshVersionQueries(db)
	meshQueries := configuration.NewMeshQueries(db)
	inputResponseQueries := configuration.NewInputResponseQueries(db)
	linkResponseQueries := configuration.NewLinkResponseQueries(db)
	mcpConnectionQueries := configuration.NewMcpConnectionQueries(db)
	mcpConnectionAgentAssociationQueries := configuration.NewMcpConnectionAgentAssociationQueries(db)
	apiKeyQueries := configuration.NewApiKeyQueries(db)
	webhookDestinationQueries := configuration.NewWebhookDestinationQueries(db)
	webhookHandlerQueries := configuration.NewWebhookHandlerQueries(db)
	modelProviderQueries := configuration.NewModelProviderQueries(db)
	modelProfileQueries := configuration.NewModelProfileQueries(db)
	embeddingProfileQueries := configuration.NewEmbeddingProfileQueries(db)
	memoryStoreQueries := configuration.NewMemoryStoreQueries(db)
	memoryStoreScopeQueries := configuration.NewMemoryStoreScopeQueries(db)
	memoryInteractionProfileQueries := configuration.NewMemoryInteractionProfileQueries(db)
	memoryInteractionProfileAgentAssociationQueries := configuration.NewMemoryInteractionProfileAgentAssociationQueries(db)
	modelSetQueries := configuration.NewModelSetQueries(db)
	modelSetRuleQueries := configuration.NewModelSetRuleQueries(db)
	routeQueries := configuration.NewRouteQueries(db)
	snapshotQueries := trace.NewTraceSnapshotQueries(db)
	traceQueries := trace.NewTraceQueries(db)
	requestQueries := trace.NewTraceRequestQueries(db)
	messageQueries := trace.NewTraceMessageQueries(db)
	hopQueries := trace.NewTraceHopQueries(db)
	modelTraceQueries := trace.NewTraceModelQueries(db)
	conversationResourceQueries := conversation.NewConversationResourceQueries(db)
	conversationQueries := conversation.NewConversationQueries(db)
	conversationRequestQueries := conversation.NewConversationRequestQueries(db)
	requestOutputQueries := conversation.NewConversationRequestOutputQueries(db)

	installedParticleQueries := configuration.NewInstalledParticleQueries(db)
	particleArtifactQueries := configuration.NewParticleArtifactQueries(db)
	particleCredentialQueries := configuration.NewParticleCredentialQueries(db)
	particleCredentialSecretQueries := configuration.NewParticleCredentialSecretQueries(db)
	particleAgentAssociationQueries := configuration.NewParticleAgentAssociationQueries(db)
	workspaceQueries := configuration.NewWorkspaceQueries(db)
	installedParticleMountQueries := configuration.NewInstalledParticleMountQueries(db)
	workspacePendingDeleteQueries := configuration.NewWorkspacePendingDeleteQueries(db)

	taskDefinitionQueries := configuration.NewTaskDefinitionQueries(db)
	taskAgentAssociationQueries := configuration.NewTaskAgentAssociationQueries(db)

	return &Resolver{
		agentVersionQueries:                             agentVersionQueries,
		agentQueries:                                    agentQueries,
		inputQueries:                                    inputQueries,
		linkQueries:                                     linkQueries,
		meshVersionQueries:                              meshVersionQueries,
		meshQueries:                                     meshQueries,
		inputResponseQueries:                            inputResponseQueries,
		linkResponseQueries:                             linkResponseQueries,
		mcpConnectionQueries:                            mcpConnectionQueries,
		mcpConnectionAgentAssociationQueries:            mcpConnectionAgentAssociationQueries,
		mcpConnectionSubscriptionQueries:                configuration.NewMcpConnectionSubscriptionQueries(db),
		mcpConnectionTunnelKeyQueries:                   configuration.NewMcpConnectionTunnelKeyQueries(db),
		mcpTunnelStore:                                  confruntime.NewMcpTunnelStore(db),
		apiKeyQueries:                                   apiKeyQueries,
		webhookDestinationQueries:                       webhookDestinationQueries,
		webhookHandlerQueries:                           webhookHandlerQueries,
		modelProviderQueries:                            modelProviderQueries,
		modelProfileQueries:                             modelProfileQueries,
		embeddingProfileQueries:                         embeddingProfileQueries,
		memoryStoreQueries:                              memoryStoreQueries,
		memoryStoreScopeQueries:                         memoryStoreScopeQueries,
		memoryInteractionProfileQueries:                 memoryInteractionProfileQueries,
		memoryInteractionProfileAgentAssociationQueries: memoryInteractionProfileAgentAssociationQueries,
		modelSetQueries:                                 modelSetQueries,
		modelSetRuleQueries:                             modelSetRuleQueries,
		traceQueries:                                    traceQueries,
		requestQueries:                                  requestQueries,
		messageQueries:                                  messageQueries,
		hopQueries:                                      hopQueries,
		modelTraceQueries:                               modelTraceQueries,
		snapshotQueries:                                 snapshotQueries,
		conversationResourceQueries:                     conversationResourceQueries,
		conversationQueries:                             conversationQueries,
		conversationRequestQueries:                      conversationRequestQueries,
		requestOutputQueries:                            requestOutputQueries,
		mcpConnectionStore:                              mcpConnectionStore,
		oauthClient:                                     oauthClient,
		gateway:                                         gateway,
		db:                                              db,
		mcpRoundTripper:                                 mcpRoundTripper,
		routeQueries:                                    routeQueries,
		installedParticleQueries:                        installedParticleQueries,
		particleArtifactQueries:                         particleArtifactQueries,
		particleCredentialQueries:                       particleCredentialQueries,
		particleCredentialSecretQueries:                 particleCredentialSecretQueries,
		particleAgentAssociationQueries:                 particleAgentAssociationQueries,
		workspaceQueries:                                workspaceQueries,
		installedParticleMountQueries:                   installedParticleMountQueries,
		workspacePendingDeleteQueries:                   workspacePendingDeleteQueries,
		particleService:                                 particleService,
		oauthExchangeStore:                              oauthExchangeStore,
		oauthCallbackURL:                                oauthCallbackURL,
		taskDefinitionQueries:                           taskDefinitionQueries,
		taskAgentAssociationQueries:                     taskAgentAssociationQueries,
		skillQueries:                                    configuration.NewSkillQueries(db),
		skillAgentAssociationQueries:                    configuration.NewSkillAgentAssociationQueries(db),
		skillFileQueries:                                configuration.NewSkillFileQueries(db),
		workspaceRegistry:                               workspaceRegistry,
		workspaceDownloads:                              workspaceDownloads,
		memoryService:                                   memoryService,
	}
}
