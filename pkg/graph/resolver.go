package graph

//go:generate go run generate.go

import (
	"net/http"
	"time"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/filetransfer"
)

// maxContentFieldSize is the most content a field such as SkillFile.content
// returns, or an input such as SkillSourceFile.text takes. Larger content is
// read from the field's downloadURL, and given as an upload.
const maxContentFieldSize = 64 << 10

// maxUploadSize is the most an upload holds: the most any mutation that takes
// an upload allows, a particle artifact's.
const maxUploadSize = particle.MaxArtifactSize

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
	webhookHandlerCallQueries                       configuration.WebhookHandlerCallQueries
	webhookHandlerArtifactQueries                   configuration.WebhookHandlerArtifactQueries
	modelProviderQueries                            configuration.ModelProviderQueries
	modelProfileQueries                             configuration.ModelProfileQueries
	embeddingProfileQueries                         configuration.EmbeddingProfileQueries
	providers                                       *provider.Registry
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
	// conversations deletes conversations, ending their active requests
	// first.
	conversations                   *convruntime.ConversationStore
	conversationRequestQueries      conversation.ConversationRequestQueries
	requestOutputQueries            conversation.ConversationRequestOutputQueries
	boundaryDecisionQueries         conversation.BoundaryDecisionQueries
	mcpConnectionStore              mcp.ConnectionStore
	gateway                         *mcp.Gateway
	mcpRoundTripper                 http.RoundTripper
	oauthHTTPClient                 *http.Client
	scopeChecker                    authz.ScopeChecker
	oauthClient                     *mcp.OAuthClient
	installedParticleQueries        configuration.InstalledParticleQueries
	particleArtifactQueries         configuration.ParticleArtifactQueries
	credentials                     credential.Service
	particleAgentAssociationQueries configuration.ParticleAgentAssociationQueries
	workspaceQueries                configuration.WorkspaceQueries
	installedParticleMountQueries   configuration.InstalledParticleMountQueries
	particleService                 *particle.Service
	// particleRunner runs the particle calls and health checks an operator
	// asks for.
	particleRunner particle.Runner
	webhookRuntime *webhook.Runtime
	// blobs keeps the content of particle artifacts, webhook handler code
	// and skill files.
	blobs                               *blob.Store[configuration.BlobID]
	oauthExchangeStore                  oauth.ExchangeStore
	oauthCallbackURL                    string
	taskDefinitionQueries               configuration.TaskDefinitionQueries
	taskDefinitionUIFormQueries         configuration.TaskDefinitionUIFormQueries
	taskAgentAssociationQueries         configuration.TaskAgentAssociationQueries
	skillQueries                        configuration.SkillQueries
	skillAgentAssociationQueries        configuration.SkillAgentAssociationQueries
	skillFileQueries                    configuration.SkillFileQueries
	workspaceRegistry                   *workspace.Registry
	workspaceFileTransfers              *filetransfer.Issuer
	memoryService                       *memory.Service
	accessPointQueries                  configuration.AccessPointQueries
	accessPointIssuerQueries            configuration.AccessPointIssuerQueries
	accessPointClientQueries            configuration.AccessPointClientQueries
	accessPointClientSecretQueries      configuration.AccessPointClientSecretQueries
	accessPointClientRedirectUriQueries configuration.AccessPointClientRedirectUriQueries
	boundaryQueries                     configuration.BoundaryQueries
	boundarySource                      *confruntime.BoundarySource
	boundaryDefinitions                 *confruntime.BoundaryDefinitions
	routeProvider                       *confruntime.RouteProvider
	// slackBlocks checks the blocks of a slack_block_kit form with Slack, when
	// a task definition mutation asks for it.
	slackBlocks *slackBlocksChecker
}

func NewResolver(
	db *tx.DB,
	credentials credential.Service,
	mcpConnectionStore mcp.ConnectionStore,
	oauthClient *mcp.OAuthClient,
	oauthExchangeStore oauth.ExchangeStore,
	oauthCallbackURL string,
	gateway *mcp.Gateway,
	mcpRoundTripper http.RoundTripper,
	particleService *particle.Service,
	particleRunner particle.Runner,
	webhookRuntime *webhook.Runtime,
	workspaceRegistry *workspace.Registry,
	workspaceFileTransfers *filetransfer.Issuer,
	memoryService *memory.Service,
	conversations *convruntime.ConversationStore,
	scopeChecker authz.ScopeChecker,
	blobs *blob.Store[configuration.BlobID],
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
	webhookHandlerArtifactQueries := configuration.NewWebhookHandlerArtifactQueries(db)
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
	particleAgentAssociationQueries := configuration.NewParticleAgentAssociationQueries(db)
	workspaceQueries := configuration.NewWorkspaceQueries(db)
	installedParticleMountQueries := configuration.NewInstalledParticleMountQueries(db)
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
		accessPointQueries:                              configuration.NewAccessPointQueries(db),
		accessPointIssuerQueries:                        configuration.NewAccessPointIssuerQueries(db),
		accessPointClientQueries:                        configuration.NewAccessPointClientQueries(db),
		accessPointClientSecretQueries:                  configuration.NewAccessPointClientSecretQueries(db),
		accessPointClientRedirectUriQueries:             configuration.NewAccessPointClientRedirectUriQueries(db),
		boundaryQueries:                                 configuration.NewBoundaryQueries(db),
		boundarySource:                                  confruntime.NewBoundarySource(db),
		boundaryDefinitions:                             confruntime.NewBoundaryDefinitions(db),
		routeProvider:                                   confruntime.NewRouteProvider(db),
		apiKeyQueries:                                   apiKeyQueries,
		webhookDestinationQueries:                       webhookDestinationQueries,
		webhookHandlerQueries:                           webhookHandlerQueries,
		webhookHandlerCallQueries:                       configuration.NewWebhookHandlerCallQueries(db),
		modelProviderQueries:                            modelProviderQueries,
		modelProfileQueries:                             modelProfileQueries,
		embeddingProfileQueries:                         embeddingProfileQueries,
		providers:                                       provider.Default,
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
		conversations:                                   conversations,
		boundaryDecisionQueries:                         conversation.NewBoundaryDecisionQueries(db),
		conversationRequestQueries:                      conversationRequestQueries,
		requestOutputQueries:                            requestOutputQueries,
		mcpConnectionStore:                              mcpConnectionStore,
		oauthClient:                                     oauthClient,
		gateway:                                         gateway,
		db:                                              db,
		mcpRoundTripper:                                 mcpRoundTripper,
		oauthHTTPClient:                                 &http.Client{Transport: mcpRoundTripper, Timeout: 30 * time.Second},
		scopeChecker:                                    scopeChecker,
		routeQueries:                                    routeQueries,
		installedParticleQueries:                        installedParticleQueries,
		webhookHandlerArtifactQueries:                   webhookHandlerArtifactQueries,
		particleArtifactQueries:                         particleArtifactQueries,
		credentials:                                     credentials,
		particleAgentAssociationQueries:                 particleAgentAssociationQueries,
		workspaceQueries:                                workspaceQueries,
		installedParticleMountQueries:                   installedParticleMountQueries,
		particleService:                                 particleService,
		particleRunner:                                  particleRunner,
		webhookRuntime:                                  webhookRuntime,
		blobs:                                           blobs,
		oauthExchangeStore:                              oauthExchangeStore,
		oauthCallbackURL:                                oauthCallbackURL,
		taskDefinitionQueries:                           taskDefinitionQueries,
		taskDefinitionUIFormQueries:                     configuration.NewTaskDefinitionUIFormQueries(db),
		taskAgentAssociationQueries:                     taskAgentAssociationQueries,
		skillQueries:                                    configuration.NewSkillQueries(db),
		skillAgentAssociationQueries:                    configuration.NewSkillAgentAssociationQueries(db),
		skillFileQueries:                                configuration.NewSkillFileQueries(db),
		workspaceRegistry:                               workspaceRegistry,
		workspaceFileTransfers:                          workspaceFileTransfers,
		memoryService:                                   memoryService,
		slackBlocks:                                     &slackBlocksChecker{client: &http.Client{Timeout: slackCheckTimeout}, url: slackBlocksValidateURL},
	}
}
