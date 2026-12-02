package configuration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type AgentID = common.EntityID[Agent]
type BlobID = common.EntityID[Blob]
type AgentVersionID = common.EntityID[AgentVersion]
type McpConnectionAgentAssociationID = common.EntityID[McpConnectionAgentAssociation]
type InputID = common.EntityID[Input]
type InputResponseID = common.EntityID[InputResponse]
type LinkID = common.EntityID[Link]
type LinkResponseID = common.EntityID[LinkResponse]
type MeshID = common.EntityID[Mesh]
type MeshVersionID = common.EntityID[MeshVersion]
type McpConnectionID = common.EntityID[McpConnection]
type McpConnectionSubscriptionID = common.EntityID[McpConnectionSubscription]
type McpConnectionTunnelKeyID = common.EntityID[McpConnectionTunnelKey]
type ApiKeyID = common.EntityID[ApiKey]
type WebhookDestinationID = common.EntityID[WebhookDestination]
type WebhookHandlerID = common.EntityID[WebhookHandler]
type WebhookHandlerArtifactID = common.EntityID[WebhookHandlerArtifact]
type ModelProviderID = common.EntityID[ModelProvider]
type ModelProfileID = common.EntityID[ModelProfile]
type EmbeddingProfileID = common.EntityID[EmbeddingProfile]
type MemoryStoreID = common.EntityID[MemoryStore]
type MemoryStoreScopeID = common.EntityID[MemoryStoreScope]
type MemoryInteractionProfileID = common.EntityID[MemoryInteractionProfile]
type MemoryInteractionProfileAgentAssociationID = common.EntityID[MemoryInteractionProfileAgentAssociation]
type ModelSetID = common.EntityID[ModelSet]
type ModelSetRuleID = common.EntityID[ModelSetRule]
type InstalledParticleID = common.EntityID[InstalledParticle]
type ParticleArtifactID = common.EntityID[ParticleArtifact]
type ParticleAgentAssociationID = common.EntityID[ParticleAgentAssociation]
type RouteID = common.EntityID[Route]
type TaskDefinitionID = common.EntityID[TaskDefinition]
type TaskAgentAssociationID = common.EntityID[TaskAgentAssociation]
type TaskDefinitionUIFormID = common.EntityID[TaskDefinitionUIForm]
type SkillID = common.EntityID[Skill]
type SkillAgentAssociationID = common.EntityID[SkillAgentAssociation]
type SkillFileID = common.EntityID[SkillFile]
type WorkspaceID = common.EntityID[Workspace]
type InstalledParticleMountID = common.EntityID[InstalledParticleMount]
type WorkspacePendingDeleteID = common.EntityID[WorkspacePendingDelete]
type AccessPointID = common.EntityID[AccessPoint]
type AccessPointIssuerID = common.EntityID[AccessPointIssuer]
type AccessPointClientID = common.EntityID[AccessPointClient]
type AccessPointClientSecretID = common.EntityID[AccessPointClientSecret]
type AccessPointClientRedirectUriID = common.EntityID[AccessPointClientRedirectUri]
type BoundaryID = common.EntityID[Boundary]
type BoundaryRuleID = common.EntityID[BoundaryRule]
type BoundaryModificationID = common.EntityID[BoundaryModification]
type BoundaryModificationSetTagID = common.EntityID[BoundaryModificationSetTag]
type BoundaryModificationSetArgumentID = common.EntityID[BoundaryModificationSetArgument]

type EncodedAgentID = common.EncodedID[Agent]
type EncodedBlobID = common.EncodedID[Blob]
type EncodedAgentVersionID = common.EncodedID[AgentVersion]
type EncodedMcpConnectionAgentAssociationID = common.EncodedID[McpConnectionAgentAssociation]
type EncodedInputID = common.EncodedID[Input]
type EncodedInputResponseID = common.EncodedID[InputResponse]
type EncodedLinkID = common.EncodedID[Link]
type EncodedLinkResponseID = common.EncodedID[LinkResponse]
type EncodedMeshID = common.EncodedID[Mesh]
type EncodedMeshVersionID = common.EncodedID[MeshVersion]
type EncodedMcpConnectionID = common.EncodedID[McpConnection]
type EncodedMcpConnectionSubscriptionID = common.EncodedID[McpConnectionSubscription]
type EncodedMcpConnectionTunnelKeyID = common.EncodedID[McpConnectionTunnelKey]
type EncodedApiKeyID = common.EncodedID[ApiKey]
type EncodedWebhookDestinationID = common.EncodedID[WebhookDestination]
type EncodedWebhookHandlerID = common.EncodedID[WebhookHandler]
type EncodedWebhookHandlerArtifactID = common.EncodedID[WebhookHandlerArtifact]
type EncodedModelProviderID = common.EncodedID[ModelProvider]
type EncodedModelProfileID = common.EncodedID[ModelProfile]
type EncodedEmbeddingProfileID = common.EncodedID[EmbeddingProfile]
type EncodedMemoryStoreID = common.EncodedID[MemoryStore]
type EncodedMemoryStoreScopeID = common.EncodedID[MemoryStoreScope]
type EncodedMemoryInteractionProfileID = common.EncodedID[MemoryInteractionProfile]
type EncodedMemoryInteractionProfileAgentAssociationID = common.EncodedID[MemoryInteractionProfileAgentAssociation]
type EncodedModelSetID = common.EncodedID[ModelSet]
type EncodedModelSetRuleID = common.EncodedID[ModelSetRule]
type EncodedInstalledParticleID = common.EncodedID[InstalledParticle]
type EncodedParticleArtifactID = common.EncodedID[ParticleArtifact]
type EncodedParticleAgentAssociationID = common.EncodedID[ParticleAgentAssociation]
type EncodedRouteID = common.EncodedID[Route]
type EncodedTaskDefinitionID = common.EncodedID[TaskDefinition]
type EncodedTaskAgentAssociationID = common.EncodedID[TaskAgentAssociation]
type EncodedTaskDefinitionUIFormID = common.EncodedID[TaskDefinitionUIForm]
type EncodedSkillID = common.EncodedID[Skill]
type EncodedSkillAgentAssociationID = common.EncodedID[SkillAgentAssociation]
type EncodedSkillFileID = common.EncodedID[SkillFile]
type EncodedWorkspaceID = common.EncodedID[Workspace]
type EncodedInstalledParticleMountID = common.EncodedID[InstalledParticleMount]
type EncodedWorkspacePendingDeleteID = common.EncodedID[WorkspacePendingDelete]
type EncodedAccessPointID = common.EncodedID[AccessPoint]
type EncodedAccessPointIssuerID = common.EncodedID[AccessPointIssuer]
type EncodedAccessPointClientID = common.EncodedID[AccessPointClient]
type EncodedAccessPointClientSecretID = common.EncodedID[AccessPointClientSecret]
type EncodedAccessPointClientRedirectUriID = common.EncodedID[AccessPointClientRedirectUri]
type EncodedBoundaryID = common.EncodedID[Boundary]
type EncodedBoundaryRuleID = common.EncodedID[BoundaryRule]
type EncodedBoundaryModificationID = common.EncodedID[BoundaryModification]
type EncodedBoundaryModificationSetTagID = common.EncodedID[BoundaryModificationSetTag]
type EncodedBoundaryModificationSetArgumentID = common.EncodedID[BoundaryModificationSetArgument]

type LinkStableID string

func (l LinkStableID) MarshalGQL(w io.Writer) {
	v := "clns_" + string(l)
	b, _ := json.Marshal(v)
	w.Write(b)
}

func (l *LinkStableID) UnmarshalGQL(v interface{}) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("link stable id must be a string")
	}
	if !strings.HasPrefix(s, "clns_") {
		return fmt.Errorf("link stable id must have prefix 'clns_'")
	}
	*l = LinkStableID(s[len("clns_"):])
	return nil
}

func init() {
	common.RegisterIDType[Agent]("cagt")
	common.RegisterIDType[AgentVersion]("cagv")
	common.RegisterIDType[Input]("cinp")
	common.RegisterIDType[InputResponse]("cinr")
	common.RegisterIDType[Link]("clnk")
	common.RegisterIDType[LinkResponse]("clnr")
	common.RegisterIDType[Mesh]("cmsh")
	common.RegisterIDType[MeshVersion]("cmsv")
	common.RegisterIDType[McpConnection]("cmco")
	common.RegisterIDType[McpConnectionSubscription]("csub")
	common.RegisterIDType[McpConnectionTunnelKey]("ptk")
	common.RegisterIDType[ApiKey]("ckey")
	common.RegisterIDType[WebhookDestination]("chkd")
	common.RegisterIDType[WebhookHandlerArtifact]("cwha")
	common.RegisterIDType[ModelProvider]("cmpo")
	common.RegisterIDType[ModelProfile]("cmpr")
	common.RegisterIDType[EmbeddingProfile]("cemp")
	common.RegisterIDType[MemoryStore]("cmst")
	common.RegisterIDType[MemoryStoreScope]("cmss")
	common.RegisterIDType[MemoryInteractionProfile]("cmip")
	common.RegisterIDType[MemoryInteractionProfileAgentAssociation]("cmia")
	common.RegisterIDType[ModelSet]("cmds")
	common.RegisterIDType[ModelSetRule]("cmsr")
	common.RegisterIDType[InstalledParticle]("cipa")
	common.RegisterIDType[ParticleArtifact]("cpar")
	common.RegisterIDType[ParticleAgentAssociation]("cpaa")
	common.RegisterIDType[TaskDefinition]("ctsk")
	common.RegisterIDType[TaskAgentAssociation]("ctaa")
	common.RegisterIDType[TaskDefinitionUIForm]("ctuf")
	common.RegisterIDType[Skill]("cskl")
	common.RegisterIDType[SkillAgentAssociation]("cska")
	common.RegisterIDType[SkillFile]("cskf")
	common.RegisterIDType[Route]("crte")
	common.RegisterIDType[Workspace]("cwsp")
	common.RegisterIDType[InstalledParticleMount]("cipm")
	common.RegisterIDType[WorkspacePendingDelete]("cwpd")
	common.RegisterIDType[AccessPoint]("capt")
	common.RegisterIDType[AccessPointIssuer]("capi")
	common.RegisterIDType[AccessPointClient]("capc")
	common.RegisterIDType[AccessPointClientSecret]("caps")
	common.RegisterIDType[AccessPointClientRedirectUri]("capr")
	common.RegisterIDType[Boundary]("cbnd")
	common.RegisterIDType[BoundaryRule]("cbru")
	common.RegisterIDType[BoundaryModification]("cbmo")
	common.RegisterIDType[BoundaryModificationSetTag]("cbmt")
	common.RegisterIDType[BoundaryModificationSetArgument]("cbma")
}

type Agent struct {
	ID          AgentID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]
	CreatedAt   time.Time `modelg:"computed"`
	UpdatedAt   time.Time `modelg:"computed"`
}

type agentQueries interface {
	FindAllAgents(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Agent, string], error)
	FindAllAgentsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	DeleteAgent(ctx context.Context, agentID AgentID) error
	FindMeshAgentCount(ctx context.Context, agentID AgentID) (int, error)
}

type AgentVersion struct {
	ID                 AgentVersionID `modelg:"pk,computed"`
	AgentID            AgentID        `modelg:"immutable"`
	IsLatest           bool           `modelg:"computed"`
	Ordinal            int            `modelg:"computed"`
	Label              optional.Optional[string]
	Identity           optional.Optional[string]
	TaskInstructions   string
	Tags               []*common.Tag `modelg:"converter:json"`
	ModelComplexity    model.Complexity
	InputMessageType   *serializable.TMap
	SendThinkingToUser optional.Optional[bool]
	SendMessagesToUser optional.Optional[bool]
	CreatedAt          time.Time `modelg:"computed"`
}

type AgentVersionCreateParams struct {
	AgentID            AgentID `modelg:"immutable"`
	Label              optional.Optional[string]
	Identity           optional.Optional[string]
	TaskInstructions   optional.Optional[string]
	Tags               optional.Optional[[]*common.Tag] `modelg:"converter:json"`
	ModelComplexity    optional.Optional[model.Complexity]
	InputMessageType   optional.Optional[*serializable.TMap]
	SendThinkingToUser optional.Optional[bool]
	SendMessagesToUser optional.Optional[bool]
}

type agentVersionQueries interface {
	CreateAgentVersion(ctx context.Context, params *AgentVersionCreateParams) (*AgentVersion, error)
	GetLatestAgentVersion(ctx context.Context, agentID AgentID) (*AgentVersion, error)
	FindAllAgentVersions(ctx context.Context, agentID AgentID, page *common.OrderByDefaultPageParameters[int], query optional.Optional[string]) (common.PagedRowSet[AgentVersion, int], error)
	FindAllAgentVersionsCount(ctx context.Context, agentID AgentID, query optional.Optional[string]) (int, error)
	LabelAgentVersion(ctx context.Context, agentVersionID AgentVersionID, label string) (*AgentVersion, error)
	DeleteAgentVersion(ctx context.Context, agentVersionID AgentVersionID) error
}

type Input struct {
	ID             InputID       `modelg:"pk,computed"`
	MeshVersionID  MeshVersionID `modelg:"immutable"`
	AgentVersionID AgentVersionID
	Name           string
	UpdatedAt      time.Time `modelg:"computed"`
	CreatedAt      time.Time `modelg:"computed"`
}

type InputUpdateParams struct {
	NewInputName      optional.Optional[string]
	NewAgentVersionID optional.Optional[AgentVersionID]
}

type inputQueries interface {
	Get(ctx context.Context, ID InputID) (*Input, error)
	CreateInput(ctx context.Context, meshVersionID MeshVersionID, name string, agentVersionID AgentVersionID) (*Input, error)
	DeleteInput(ctx context.Context, id InputID) error
	FindInputsForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*Input, error)
	UpdateInput(ctx context.Context, id InputID, params *InputUpdateParams) (*Input, error)
}

type InputResponse struct {
	ID          InputResponseID `modelg:"pk,computed"`
	InputID     InputID         `modelg:"immutable"`
	Name        string
	Description string
	MessageType *serializable.TMap
	UpdatedAt   time.Time `modelg:"computed"`
	CreatedAt   time.Time `modelg:"computed"`
}

type InputResponseCreateParams struct {
	Name        string
	Description string
	MessageType *serializable.TMap
}

type InputResponseUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	MessageType optional.Optional[*serializable.TMap]
}

type inputResponseQueries interface {
	CreateInputResponse(ctx context.Context, inputID InputID, params *InputResponseCreateParams) (*InputResponse, error)
	DeleteInputResponse(ctx context.Context, id InputResponseID) error
	UpdateInputResponse(ctx context.Context, id InputResponseID, params *InputResponseUpdateParams) (*InputResponse, error)
	FindResponsesForInput(ctx context.Context, inputID InputID) ([]*InputResponse, error)
	FindInputResponsesForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*InputResponse, error)
}

type Link struct {
	ID                 LinkID         `modelg:"pk,computed"`
	StableID           LinkStableID   `modelg:"computed"`
	MeshVersionID      MeshVersionID  `modelg:"immutable"`
	FromAgentVersionID AgentVersionID `modelg:"immutable"`
	ToAgentVersionID   AgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	UpdatedAt          time.Time `modelg:"computed"`
	CreatedAt          time.Time `modelg:"computed"`
}

type LinkStable struct{}

type LinkCreateParams struct {
	MeshVersionID      MeshVersionID
	FromAgentVersionID AgentVersionID
	ToAgentVersionID   AgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
}

type LinkUpdateParams struct {
	Name                  optional.Optional[string]
	Description           optional.Optional[string]
	TransfersControl      optional.Optional[bool]
	NewToAgentVersionID   optional.Optional[AgentVersionID]
	NewFromAgentVersionID optional.Optional[AgentVersionID]
}

type linkQueries interface {
	Get(ctx context.Context, ID LinkID) (*Link, error)
	GetDraftLinkByStableID(ctx context.Context, stableID LinkStableID) (*Link, error)
	CreateLink(ctx context.Context, params *LinkCreateParams) (*Link, error)
	DeleteLink(ctx context.Context, id LinkID) error
	FindLinksForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*Link, error)
	FindOutboundLinksForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*Link, error)
	FindInboundLinksForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*Link, error)
	UpdateLink(ctx context.Context, id LinkID, params *LinkUpdateParams) (*Link, error)
}

type LinkResponse struct {
	ID          LinkResponseID `modelg:"pk,computed"`
	LinkID      LinkID         `modelg:"immutable"`
	Name        string
	Description string
	MessageType *serializable.TMap
	UpdatedAt   time.Time `modelg:"computed"`
	CreatedAt   time.Time `modelg:"computed"`
}

type LinkResponseCreateParams struct {
	Name        string
	Description string
	MessageType *serializable.TMap
}

type LinkResponseUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	MessageType optional.Optional[*serializable.TMap]
}

type linkResponseQueries interface {
	CreateLinkResponse(ctx context.Context, linkID LinkID, params *LinkResponseCreateParams) (*LinkResponse, error)
	DeleteLinkResponse(ctx context.Context, id LinkResponseID) error
	UpdateLinkResponse(ctx context.Context, id LinkResponseID, params *LinkResponseUpdateParams) (*LinkResponse, error)
	FindResponsesForLink(ctx context.Context, linkID LinkID) ([]*LinkResponse, error)
	FindLinkResponsesForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*LinkResponse, error)
}

type Mesh struct {
	ID            MeshID `modelg:"pk,computed"`
	Name          string
	Description   optional.Optional[string]
	MemoryStoreID optional.Optional[MemoryStoreID]

	Tags      []*common.Tag `modelg:"converter:json"`
	CreatedAt time.Time     `modelg:"computed"`
	UpdatedAt time.Time     `modelg:"computed"`
}

type MeshCreateParams struct {
	Name          string
	Description   optional.Optional[string]
	Tags          []*common.Tag `modelg:"converter:json"`
	ModelSetID    ModelSetID
	MemoryStoreID optional.Optional[MemoryStoreID]
}

type meshQueries interface {
	createMesh(ctx context.Context, params *MeshCreateParams) (*Mesh, error)
	createInitialMeshVersion(ctx context.Context, meshID MeshID, modelSetID ModelSetID) error
	FindAllMeshes(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Mesh, string], error)
	FindAllMeshesCount(ctx context.Context, query optional.Optional[string]) (int, error)
	DeleteMesh(ctx context.Context, meshID MeshID) error
	FindVersionLabels(ctx context.Context, meshID MeshID) ([]string, error)
	FindMeshForVersion(ctx context.Context, meshVersionID MeshVersionID) (*Mesh, error)
}

type MeshVersion struct {
	ID         MeshVersionID `modelg:"pk,computed"`
	MeshID     MeshID        `modelg:"immutable"`
	ModelSetID ModelSetID
	IsDraft    bool `modelg:"computed"`
	Ordinal    int  `modelg:"computed"`
	Label      optional.Optional[string]
	CreatedAt  time.Time `modelg:"computed"`
	UpdatedAt  time.Time `modelg:"computed"`
}

type meshVersionQueries interface {
	GetMeshVersion(ctx context.Context, id MeshVersionID) (*MeshVersion, error)
	GetMeshVersionByLabel(ctx context.Context, meshID MeshID, label string) (*MeshVersion, error)
	GetDraftMeshVersion(ctx context.Context, meshID MeshID) (*MeshVersion, error)
	GetMeshVersionByOrdinal(ctx context.Context, meshID MeshID, ordinal int) (*MeshVersion, error)
	FindDraftMeshVersionsUsingAgent(ctx context.Context, agentID AgentID) ([]*MeshVersion, error)
	FindAllMeshVersions(ctx context.Context, meshID MeshID, page *common.OrderByDefaultPageParameters[int], query optional.Optional[string]) (common.PagedRowSet[MeshVersion, int], error)
	FindAllMeshVersionsCount(ctx context.Context, meshID MeshID, query optional.Optional[string]) (int, error)
	UpdateModelSet(ctx context.Context, meshVersionID MeshVersionID, modelSetID ModelSetID) (*MeshVersion, error)
	deleteMeshVersion(ctx context.Context, meshVersionID MeshVersionID) error
	labelMeshVersion(ctx context.Context, meshVersionID MeshVersionID, label string) (*MeshVersion, error)
	labelDraftMeshVersion(ctx context.Context, meshID MeshID, label string) (*MeshVersion, error)
	UnlabelMeshVersion(ctx context.Context, meshVersionID MeshVersionID) (*MeshVersion, error)
	createMeshVersion(ctx context.Context, meshID MeshID, modelSetID ModelSetID, isDraft bool) (*MeshVersion, error)
	findMeshLinks(ctx context.Context, meshVersionID MeshVersionID) ([]*Link, error)
	copyLink(ctx context.Context, sourceLinkID LinkID, targetMeshVersionID MeshVersionID) (*Link, error)
	copyLinkResponses(ctx context.Context, sourceLinkID LinkID, targetLinkID LinkID) ([]*LinkResponse, error)
	findMeshInputs(ctx context.Context, meshVersionID MeshVersionID) ([]*Input, error)
	copyInput(ctx context.Context, sourceInputID InputID, targetMeshVersionID MeshVersionID) (*Input, error)
	copyInputResponses(ctx context.Context, sourceInputID InputID, targetInputID InputID) ([]*InputResponse, error)
	IsMeshVersion(ctx context.Context, meshID MeshID, meshVersionID MeshVersionID) (bool, error)
}

type McpConnection struct {
	ID        McpConnectionID `modelg:"pk,computed"`
	Name      string
	Transport McpConnectionTransport
	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type McpConnectionTransport interface {
	isMcpConnectionTransport()
}

type McpConnectionTransportHTTP struct {
	URL                string
	AuthenticationType McpConnectionAuthenticationType
	// Headers are sent on every request to the server, in addition to whatever
	// the connection's authentication adds. They are part of the connection's
	// configuration rather than its credentials, so they are readable back.
	Headers []McpConnectionHTTPHeader `modelg:"converter:json"`
}

// McpConnectionHTTPHeader is one header sent on every request an HTTP MCP
// connection makes.
type McpConnectionHTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type McpConnectionAuthenticationType int

const (
	McpConnectionAuthenticationTypeNone McpConnectionAuthenticationType = iota
	McpConnectionAuthenticationTypeOAuthClientCredentials
	McpConnectionAuthenticationTypeOAuthAuthorizationCode
	McpConnectionAuthenticationTypeBasic
	McpConnectionAuthenticationTypeHeaders
)

func (*McpConnectionTransportHTTP) isMcpConnectionTransport() {}

// McpConnectionTransportTunnel is a connection whose server reaches mesh by
// connecting outwards, so it needs no inbound endpoint. A relay speaks the tunnel
// protocol on the server's behalf, and the connection's subscriptions decide which
// relays serve which conversations.
type McpConnectionTransportTunnel struct {
}

func (*McpConnectionTransportTunnel) isMcpConnectionTransport() {}

// McpConnectionSubscription is a named set of selection criteria over
// conversation tags, deciding which relays serve which conversations.
//
// Subscriptions do not rank against each other. A conversation may be eligible for
// several, and whichever relay polls first takes the message, so there is no
// ordering to configure.
//
// Subscriptions are configured rather than declared by whoever attaches, for two
// reasons. It gives a tunnel key something to name. And it keeps a mistyped tag,
// which matches nothing and is a mistake, distinguishable from a relay that is
// merely offline, which is the good path.
type McpConnectionSubscription struct {
	ID           McpConnectionSubscriptionID `modelg:"pk,computed"`
	ConnectionID McpConnectionID             `modelg:"immutable"`
	Name         string

	// Criteria must all be satisfied for a message to be eligible. Empty matches
	// every conversation, which is what a connection that does no routing has.
	Criteria []McpConnectionSubscriptionCriterion `modelg:"converter:json"`

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

// McpConnectionSubscriptionCriterion is one tag a conversation must carry.
type McpConnectionSubscriptionCriterion struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// McpConnectionTunnelKey is a relay credential.
//
// A key names exactly one subscription and a relay names nothing, so there is no
// subscription parameter for mesh to validate and no way for a relay to widen
// what it can reach. Several keys may name the same subscription: only the
// forward direction has to be single-valued, and many-to-one is what allows
// rotation with an overlap window and one credential per relay.
type McpConnectionTunnelKey struct {
	ID McpConnectionTunnelKeyID `modelg:"pk,computed"`

	// SubscriptionID is unset until a subscription takes this key. An unattached
	// key authenticates nothing, because resolution joins to the subscription and
	// finds no row.
	//
	// That is what lets a key be minted before the subscription it will serve has
	// been saved, so its secret can be shown when it is asked for rather than
	// after an unrelated save.
	SubscriptionID optional.Optional[McpConnectionSubscriptionID]

	// Label names the key for an operator, so laptop-bob can be told from ci
	// without resolving anything.
	Label string

	// Kid travels inside the presented credential so the key can be looked up
	// before its secret is verified.
	Kid        string `modelg:"immutable"`
	SecretHash []byte `modelg:"immutable"`

	ExpiresAt  optional.Optional[time.Time]
	RevokedAt  optional.Optional[time.Time]
	LastUsedAt optional.Optional[time.Time]
	CreatedAt  time.Time `modelg:"computed"`
	UpdatedAt  time.Time `modelg:"computed"`
}

// McpConnectionTunnelKeyResolution is what a presented credential resolves to.
//
// The connection comes from the subscription rather than from the key, so an
// unattached key produces no resolution at all.
type McpConnectionTunnelKeyResolution struct {
	ID             McpConnectionTunnelKeyID
	ConnectionID   McpConnectionID
	SubscriptionID McpConnectionSubscriptionID
	Label          string
	SecretHash     []byte
	ExpiresAt      optional.Optional[time.Time]
	RevokedAt      optional.Optional[time.Time]
}

type mcpConnectionCreateResult struct {
	ID        McpConnectionID
	CreatedAt time.Time
	UpdatedAt time.Time
}

type mcpConnectionDBState struct {
	ID        McpConnectionID
	Name      string
	Transport string
	CreatedAt time.Time
	UpdatedAt time.Time

	HttpUrl                optional.Optional[string]
	HttpAuthenticationType optional.Optional[McpConnectionAuthenticationType]
	HttpHeaders            []McpConnectionHTTPHeader `modelg:"converter:json"`
}

type mcpConnectionQueries interface {
	createMcpConnection(ctx context.Context, name string, transport string) (*mcpConnectionCreateResult, error)
	createMcpConnectionHttpSettings(ctx context.Context, connectionID McpConnectionID, params *McpConnectionTransportHTTP) error

	updateMcpConnection(ctx context.Context, id McpConnectionID, name, transport optional.Optional[string]) error

	findAllMcpConnections(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[mcpConnectionDBState, string], error)
	getMcpConnectionByID(ctx context.Context, id McpConnectionID) (*mcpConnectionDBState, error)

	FindAllMcpConnectionsCount(ctx context.Context, query optional.Optional[string]) (int, error)

	GetConnectionAgentCount(ctx context.Context, mcpConnectionID McpConnectionID) (int, error)
}

type McpConnectionAgentAssociation struct {
	ID              McpConnectionAgentAssociationID `modelg:"pk,computed"`
	AgentVersionID  AgentVersionID                  `modelg:"immutable"`
	McpConnectionID McpConnectionID                 `modelg:"immutable"`
	ToolFilter      *McpConnectionToolFilterSpec    `modelg:"converter:json"`
	CreatedAt       time.Time                       `modelg:"computed"`
}

type McpConnectionToolFilterType int

const (
	McpConnectionToolFilterTypeNone McpConnectionToolFilterType = iota
	McpConnectionToolFilterTypeList
	McpConnectionToolFilterTypePattern
)

type McpConnectionToolFilterSpec struct {
	FilterType  McpConnectionToolFilterType `json:"filterType"`
	ToolList    []string                    `json:"toolList"`
	ToolPattern string                      `json:"toolPattern"`
}

type SetMcpConnectionToolFilterInput struct {
	ToolFilter *McpConnectionToolFilterSpec `modelg:"converter:json"`
}

type mcpConnectionAgentAssociationCreateParams struct {
	AgentVersionID  AgentVersionID
	McpConnectionID McpConnectionID
	ToolFilter      *McpConnectionToolFilterSpec `modelg:"converter:json"`
}

type mcpConnectionSubscriptionQueries interface {
	CreateMcpConnectionSubscription(ctx context.Context, params *McpConnectionSubscriptionCreateParams) (*McpConnectionSubscription, error)
	UpdateMcpConnectionSubscription(ctx context.Context, id McpConnectionSubscriptionID, params *McpConnectionSubscriptionUpdateParams) error
	DeleteMcpConnectionSubscription(ctx context.Context, id McpConnectionSubscriptionID) error
	GetMcpConnectionSubscription(ctx context.Context, id McpConnectionSubscriptionID) (*McpConnectionSubscription, error)
	FindMcpConnectionSubscriptions(ctx context.Context, connectionID McpConnectionID) ([]*McpConnectionSubscription, error)
}

type mcpConnectionTunnelKeyQueries interface {
	CreateMcpConnectionTunnelKey(ctx context.Context, subscriptionID optional.Optional[McpConnectionSubscriptionID], label string, kid string, secretHash []byte, expiresAt optional.Optional[time.Time]) (*McpConnectionTunnelKey, error)
	FindMcpConnectionTunnelKeys(ctx context.Context, subscriptionID McpConnectionSubscriptionID) ([]*McpConnectionTunnelKey, error)
	GetMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID) (*McpConnectionTunnelKey, error)
	GetMcpConnectionTunnelKeyByKid(ctx context.Context, kid string) (*McpConnectionTunnelKeyResolution, error)

	// LocateMcpConnectionTunnelKey reads a key by its kid, attached or not, for a
	// caller that has to find the row before it is in a position to resolve the
	// credential. It verifies no secret.
	LocateMcpConnectionTunnelKey(ctx context.Context, kid string) (*McpConnectionTunnelKey, error)
	RevokeMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, revokedAt time.Time) error
	TouchMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, lastUsedAt time.Time) error

	// AttachMcpConnectionTunnelKey claims an unattached key for a subscription.
	// It matches only a key nothing has claimed, so attaching cannot move a key
	// from one subscription to another.
	AttachMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, subscriptionID McpConnectionSubscriptionID) (McpConnectionTunnelKeyID, error)

	// DeleteUnattachedMcpConnectionTunnelKeys discards keys nothing claimed, for
	// the page that was filled in and then abandoned.
	DeleteUnattachedMcpConnectionTunnelKeys(ctx context.Context, createdBefore time.Time) error
}

type mcpConnectionAgentAssociationQueries interface {
	SetMcpConnectionAgentAssociationToolFilter(ctx context.Context, id McpConnectionAgentAssociationID, params *SetMcpConnectionToolFilterInput) error
	FindMcpConnectionAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*McpConnectionAgentAssociation, error)
	copyLatestAgentVersion(ctx context.Context, agentID AgentID) (*AgentVersion, error)
	createMcpConnectionAgentAssociationForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, params *mcpConnectionAgentAssociationCreateParams) (*McpConnectionAgentAssociation, error)
	deleteMcpConnectionAgentAssociationForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, mcpConnectionID McpConnectionID) error
}

type ApiKey struct {
	ID          ApiKeyID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]
	Kid         string    `modelg:"immutable"`
	SecretHash  []byte    `modelg:"immutable"`
	Scopes      []string  `modelg:"converter:json"`
	CreatedAt   time.Time `modelg:"computed,immutable"`
	UpdatedAt   time.Time `modelg:"computed"`
}

type apiKeyQueries interface {
	createApiKey(ctx context.Context, params *ApiKeyCreateParams) (*ApiKey, error)
	FindAllApiKeysCount(ctx context.Context, query optional.Optional[string]) (int, error)
	FindAllApiKeys(ctx context.Context, params *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[ApiKey, string], error)
	GetApiKey(ctx context.Context, id ApiKeyID) (*ApiKey, error)
	GetApiKeyByKid(ctx context.Context, kid string) (*ApiKey, error)
}

type WebhookDestination struct {
	ID               WebhookDestinationID `modelg:"pk,computed"`
	Name             string
	Description      optional.Optional[string]
	ExternalID       string `modelg:"computed"`
	MeshID           MeshID
	RouteID          optional.Optional[MeshID]
	MeshVersionLabel optional.Optional[string]
	InputName        string
	CreatedAt        time.Time `modelg:"computed"`
	UpdatedAt        time.Time `modelg:"computed"`
}

type webhookDestinationInternalCreateParams struct {
	Name             string
	Description      optional.Optional[string]
	MeshID           MeshID
	RouteID          optional.Optional[MeshID]
	MeshVersionLabel optional.Optional[string]
	InputName        string
	ExternalID       string
}

type webhookDestinationQueries interface {
	createWebhookDestination(ctx context.Context, params *webhookDestinationInternalCreateParams) (*WebhookDestination, error)
	GetWebhookDestination(ctx context.Context, id WebhookDestinationID) (*WebhookDestination, error)
	GetWebhookDestinationByExternalID(ctx context.Context, externalID string) (*WebhookDestination, error)
	FindAllWebhookDestinationsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	FindAllWebhookDestinations(ctx context.Context, params *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[WebhookDestination, string], error)
}

type WebhookHandler struct {
	ID                   WebhookHandlerID `modelg:"pk,computed"`
	WebhookDestinationID WebhookDestinationID
	Type                 WebhookHandlerType
	ArtifactID           WebhookHandlerArtifactID
	Config               map[string]string `modelg:"converter:json"`
	CreatedAt            time.Time         `modelg:"computed"`
	UpdatedAt            time.Time         `modelg:"computed"`
}

type webhookHandlerQueries interface {
	CreateWebhookHandler(ctx context.Context, params *WebhookHandlerCreateParams) error
	DeleteWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID) error
	UpdateWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID, params *WebhookHandlerUpdateParams) error
	FindWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID) (*WebhookHandler, error)
}

type WebhookHandlerType string

const (
	WebhookHandlerTypeJavaScript WebhookHandlerType = "javascript"
)

// WebhookHandlerCall is what happened on one request a webhook destination's
// handler ran on, kept so the destination's owner can see why it did what it
// did. A trigger keeps only the five newest of each destination.
//
// Status and Message are what the sender was answered. Error says more, for
// the owner, when the answer doesn't say enough: the error a handler threw,
// or why the mesh refused the body. RequestHeaders are "Name: value" lines,
// with credentials redacted. They and RequestBody are cut to fit a budget, and
// RequestBodySize is the size of the whole body.
type WebhookHandlerCall struct {
	ID                   int64 `modelg:"pk,computed"`
	WebhookDestinationID WebhookDestinationID
	Outcome              WebhookHandlerCallOutcome
	Status               int
	Message              string
	Error                string
	Output               string
	DurationMs           int64
	RequestMethod        string
	RequestHeaders       string
	RequestBody          []byte
	RequestBodySize      int64
	ConversationID       optional.Optional[string]
	CreatedAt            time.Time `modelg:"computed"`
}

type WebhookHandlerCallOutcome string

const (
	// WebhookHandlerCallAccepted is a request the handler accepted and the
	// mesh started a conversation for.
	WebhookHandlerCallAccepted WebhookHandlerCallOutcome = "accepted"
	// WebhookHandlerCallRejected is a request the handler rejected.
	WebhookHandlerCallRejected WebhookHandlerCallOutcome = "rejected"
	// WebhookHandlerCallFailed is a request the handler failed on: it threw,
	// ran out of time, or the script didn't load.
	WebhookHandlerCallFailed WebhookHandlerCallOutcome = "failed"
	// WebhookHandlerCallUndelivered is a request the handler accepted and the
	// mesh refused, such as for a body that doesn't fit the input.
	WebhookHandlerCallUndelivered WebhookHandlerCallOutcome = "undelivered"
)

type webhookHandlerCallQueries interface {
	CreateWebhookHandlerCall(ctx context.Context, params *WebhookHandlerCallCreateParams) error
	FindWebhookHandlerCallsByDestinationID(ctx context.Context, id WebhookDestinationID) ([]*WebhookHandlerCall, error)
}

// WebhookHandlerArtifact is the code of a webhook handler, a script. Its code is kept in the blob BlobID
// names. It is deleted when its handler is removed or replaced, or its
// destination is deleted. ArtifactSize is the length of the code in bytes.
type WebhookHandlerArtifact struct {
	ID             WebhookHandlerArtifactID `modelg:"pk,computed"`
	BlobID         BlobID                   `modelg:"immutable"`
	ArtifactSHA256 string                   `modelg:"immutable" db:"artifact_sha256"`
	ArtifactSize   int64                    `modelg:"computed"`
	CreatedAt      time.Time                `modelg:"computed"`
}

type webhookHandlerArtifactQueries interface {
	GetWebhookHandlerArtifact(ctx context.Context, id WebhookHandlerArtifactID) (*WebhookHandlerArtifact, error)
	DeleteWebhookHandlerArtifact(ctx context.Context, id WebhookHandlerArtifactID) error
}

type ModelProvider struct {
	ID             ModelProviderID `modelg:"pk,computed"`
	Name           string
	Description    optional.Optional[string]
	ProviderType   ModelProviderType `modelg:"immutable"`
	ProviderConfig json.RawMessage   `modelg:"converter:json"`
	Tags           []*common.Tag     `modelg:"converter:json"`
	CreatedAt      time.Time         `modelg:"computed"`
	UpdatedAt      time.Time         `modelg:"computed"`
}

type modelProviderQueries interface {
	FindAllModelProviders(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[ModelProvider, string], error)
	FindAllModelProvidersCount(ctx context.Context, query optional.Optional[string]) (int, error)
	GetModelProvider(ctx context.Context, id ModelProviderID) (*ModelProvider, error)
}

type ModelProviderType = model.ProviderType

const (
	ModelProviderTypeAnthropic        = model.ProviderTypeAnthropic
	ModelProviderTypeOpenAI           = model.ProviderTypeOpenAI
	ModelProviderTypeGoogleGenAI      = model.ProviderTypeGoogleGenAI
	ModelProviderTypeOpenAICompatible = model.ProviderTypeOpenAICompatible
	ModelProviderTypeFireworks        = model.ProviderTypeFireworks
	ModelProviderTypeCerebras         = model.ProviderTypeCerebras
	ModelProviderTypeBedrock          = model.ProviderTypeBedrock
)

type ModelProfile struct {
	ID             ModelProfileID `modelg:"pk,computed"`
	Name           string
	Description    optional.Optional[string]
	ProviderID     ModelProviderID   `modelg:"immutable"`
	ProviderName   string            `modelg:"computed"`
	ProviderType   ModelProviderType `modelg:"computed"`
	ProviderConfig json.RawMessage   `modelg:"computed,converter:json"`
	ProfileConfig  json.RawMessage   `modelg:"converter:json"`
	Tags           []*common.Tag     `modelg:"converter:json"`
	CreatedAt      time.Time         `modelg:"computed"`
	UpdatedAt      time.Time         `modelg:"computed"`
}

type ModelProfileSummary struct {
	ID           ModelProfileID
	Name         string
	Description  optional.Optional[string]
	ProviderName string
	ProviderType ModelProviderType
}

type ModelProfileSortColumn int

const (
	ModelProfileSortColumnName ModelProfileSortColumn = iota + 1
)

func (o ModelProfileSortColumn) SQLText(mode string) string {
	switch o {
	case ModelProfileSortColumnName:
		return "(CONCAT(m.name, ':', mp.name, ':', CAST(mp.id AS varchar)))"
	default:
		return "mp.id"
	}
}

type modelProfileQueries interface {
	GetModelProfile(ctx context.Context, id ModelProfileID) (*ModelProfile, error)
	GetModelProfilesByProvider(ctx context.Context, providerID ModelProviderID) ([]*ModelProfile, error)
	GetModelProfileByProviderAndName(ctx context.Context, providerID ModelProviderID, name string) (*ModelProfile, error)
	FindAllModelProfileSummaries(ctx context.Context, params *common.OrderByPageSearchParameters[string, ModelProfileSortColumn]) (common.PagedRowSet[ModelProfileSummary, string], error)
	FindAllModelProfileSummariesCount(ctx context.Context, query optional.Optional[string]) (int, error)
}

// An EmbeddingProfile names an embedding model of a provider, with the settings
// of a call to it. A memory store names one to embed with.
type EmbeddingProfile struct {
	ID             EmbeddingProfileID `modelg:"pk,computed"`
	Name           string
	Description    optional.Optional[string]
	ProviderID     ModelProviderID   `modelg:"immutable"`
	ProviderName   string            `modelg:"computed"`
	ProviderType   ModelProviderType `modelg:"computed"`
	ProviderConfig json.RawMessage   `modelg:"computed,converter:json"`
	ProfileConfig  json.RawMessage   `modelg:"converter:json"`

	// Dimensions is the size of the vectors this profile produces. It sits
	// beside the configuration so that a reader need not parse a document that
	// differs for each provider type.
	Dimensions int

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

// An EmbeddingProfileSummary is what a list of embedding profiles returns. It
// leaves out the two configurations, which hold the credentials of the
// provider.
type EmbeddingProfileSummary struct {
	ID           EmbeddingProfileID
	Name         string
	Description  optional.Optional[string]
	ProviderName string
	ProviderType ModelProviderType
	Dimensions   int
}

type EmbeddingProfileSortColumn int

const (
	EmbeddingProfileSortColumnName EmbeddingProfileSortColumn = iota + 1
)

func (o EmbeddingProfileSortColumn) SQLText(mode string) string {
	switch o {
	case EmbeddingProfileSortColumnName:
		return "(CONCAT(m.name, ':', ep.name, ':', CAST(ep.id AS varchar)))"
	default:
		return "ep.id"
	}
}

type embeddingProfileQueries interface {
	GetEmbeddingProfile(ctx context.Context, id EmbeddingProfileID) (*EmbeddingProfile, error)
	GetEmbeddingProfilesByProvider(ctx context.Context, providerID ModelProviderID) ([]*EmbeddingProfile, error)
	GetEmbeddingProfileByProviderAndName(ctx context.Context, providerID ModelProviderID, name string) (*EmbeddingProfile, error)
	FindAllEmbeddingProfileSummaries(ctx context.Context, params *common.OrderByPageSearchParameters[string, EmbeddingProfileSortColumn]) (common.PagedRowSet[EmbeddingProfileSummary, string], error)
	FindAllEmbeddingProfileSummariesCount(ctx context.Context, query optional.Optional[string]) (int, error)
}

type ModelSet struct {
	ID                    ModelSetID `modelg:"pk,computed"`
	Name                  string
	Description           optional.Optional[string]
	DefaultModelProfileID ModelProfileID
	Tags                  []*common.Tag `modelg:"converter:json"`
	CreatedAt             time.Time     `modelg:"computed"`
	UpdatedAt             time.Time     `modelg:"computed"`
}

type modelSetQueries interface {
	FindAllModelSets(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[ModelSet, string], error)
	FindAllModelSetsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	GetModelSet(ctx context.Context, id ModelSetID) (*ModelSet, error)
}

type ModelSetRule struct {
	ID                  ModelSetRuleID `modelg:"pk,computed"`
	ModelSetID          ModelSetID     `modelg:"immutable"`
	Order               int
	Complexity          optional.Optional[model.Complexity]
	MatchTags           []*common.Tag `modelg:"converter:json"`
	ModelProfileID      ModelProfileID
	ModelProviderType   ModelProviderType `modelg:"computed"`
	ModelProviderID     ModelProviderID   `modelg:"computed"`
	ModelProviderName   string            `modelg:"computed"`
	ModelProviderConfig json.RawMessage   `modelg:"computed,converter:json"`
	ModelProfileName    string            `modelg:"computed"`
	ModelProfileConfig  json.RawMessage   `modelg:"computed,converter:json"`
}

type modelSetRuleQueries interface {
	GetEditableModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) ([]*ModelSetRule, error)
	GetAllModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) ([]*ModelSetRule, error)
	DeleteModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) error
}

// A MemoryStore is one memory of a workspace. It maps onto one partition of the
// memory engine.
//
// A store that ingests conversations takes each request, and each output of a
// request, as a document. A store that does not is written by the agents of a
// mesh and by nothing else.
type MemoryStore struct {
	ID          MemoryStoreID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]

	IngestConversations bool

	// IndexConversationMessages is read only where IngestConversations is set.
	IndexConversationMessages bool

	// EmbeddingProfileID is required where the store indexes conversation
	// messages, or where any scope of it extracts or consolidates.
	EmbeddingProfileID optional.Optional[EmbeddingProfileID]

	// UserNameTagKey is the request tag whose value ingest writes as the
	// speaker of a document. When unspecified, the speaker is unset.
	UserNameTagKey optional.Optional[string]

	// ExtractIntervalSeconds and ConsolidateIntervalSeconds are how often each
	// layer of this store is planned. Zero or less takes the default.
	ExtractIntervalSeconds     int
	ConsolidateIntervalSeconds int

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type memoryStoreQueries interface {
	GetMemoryStore(ctx context.Context, id MemoryStoreID) (*MemoryStore, error)
	GetMemoryStoreByName(ctx context.Context, name string) (*MemoryStore, error)
	GetMemoryStoreForMesh(ctx context.Context, meshID MeshID) (*MemoryStore, error)
	FindAllMemoryStores(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[MemoryStore, string], error)
	FindAllMemoryStoresCount(ctx context.Context, query optional.Optional[string]) (int, error)
	DeleteMemoryStore(ctx context.Context, id MemoryStoreID) (*MemoryStore, error)
}

// A MemoryStoreScopeKind is how a scope divides the content that it selects.
type MemoryStoreScopeKind int

const (
	// MemoryStoreScopeKindSliced processes a document one time for each value
	// its match key holds, and tags what it produces with that value.
	MemoryStoreScopeKindSliced MemoryStoreScopeKind = iota + 1

	// MemoryStoreScopeKindUnsliced processes a document one time and tags what
	// it produces with Value.
	MemoryStoreScopeKindUnsliced
)

// A MemoryStoreScope selects part of a memory store's content and describes
// what is extracted from it. It maps onto one scope of the memory engine.
type MemoryStoreScope struct {
	ID            MemoryStoreScopeID `modelg:"pk,computed"`
	MemoryStoreID MemoryStoreID      `modelg:"immutable"`
	Description   optional.Optional[string]

	// Key is the tag key that every record of this scope takes. Value is what
	// an unsliced scope writes under it; a sliced scope takes each value from
	// the document instead.
	Kind  MemoryStoreScopeKind `modelg:"immutable"`
	Key   string               `modelg:"immutable"`
	Value string               `modelg:"immutable"`

	// Match is the tag key that selects the documents of this scope. A sliced
	// scope must have one. An unsliced scope without a Match set matches every
	// document.
	Match string

	// ExtractionModelProfileID is required where ExtractionEnabled is set, and
	// ExtractionPrompt adds to the instructions of the call.
	ExtractionEnabled        bool
	ExtractionPrompt         optional.Optional[string]
	ExtractionModelProfileID optional.Optional[ModelProfileID]

	// ConsolidationModelProfileID is required where ConsolidationEnabled is
	// set, and ConsolidationPrompt adds to the instructions of the call.
	ConsolidationEnabled        bool
	ConsolidationPrompt         optional.Optional[string]
	ConsolidationModelProfileID optional.Optional[ModelProfileID]

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type memoryStoreScopeQueries interface {
	GetMemoryStoreScope(ctx context.Context, id MemoryStoreScopeID) (*MemoryStoreScope, error)
	FindMemoryStoreScopes(ctx context.Context, memoryStoreID MemoryStoreID) ([]*MemoryStoreScope, error)
	DeleteMemoryStoreScope(ctx context.Context, id MemoryStoreScopeID) error
	DeleteMemoryStoreScopesByStore(ctx context.Context, memoryStoreID MemoryStoreID) error
}

// A MemoryInteractionProfile describes how one agent reads and writes memory: what
// is put in its prompt, and what tools it holds.
//
// A profile takes effect only where the agent runs in a mesh that has memory
// attached. An agent in a mesh with none holds the profile and nothing comes of
// it, so the same agent serves both.
type MemoryInteractionProfile struct {
	ID          MemoryInteractionProfileID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]

	// ConversationHistory is nil for a profile that puts none in the prompt.
	ConversationHistory *memory.ConversationHistoryInjection `modelg:"converter:json"`

	ContextInjections []memory.ContextInjection `modelg:"converter:json"`
	QueryTools        []memory.QueryTool        `modelg:"converter:json"`
	WriteTools        []memory.WriteTool        `modelg:"converter:json"`

	// AllowExpansion gives the agent tools to read further around what an
	// injection or a query tool returned. A profile with neither has nothing
	// to expand, so it cannot set this.
	AllowExpansion bool

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type memoryInteractionProfileQueries interface {
	GetMemoryInteractionProfile(ctx context.Context, id MemoryInteractionProfileID) (*MemoryInteractionProfile, error)
	GetMemoryInteractionProfileByName(ctx context.Context, name string) (*MemoryInteractionProfile, error)
	FindAllMemoryInteractionProfiles(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[MemoryInteractionProfile, string], error)
	FindAllMemoryInteractionProfilesCount(ctx context.Context, query optional.Optional[string]) (int, error)
	DeleteMemoryInteractionProfile(ctx context.Context, id MemoryInteractionProfileID) error
}

// A MemoryInteractionProfileAgentAssociation gives one agent version one memory
// interaction profile. An agent holds any number of them.
type MemoryInteractionProfileAgentAssociation struct {
	ID                         MemoryInteractionProfileAgentAssociationID `modelg:"pk,computed"`
	AgentVersionID             AgentVersionID                             `modelg:"immutable"`
	MemoryInteractionProfileID MemoryInteractionProfileID                 `modelg:"immutable"`
	CreatedAt                  time.Time                                  `modelg:"computed"`
	UpdatedAt                  time.Time                                  `modelg:"computed"`
}

type memoryInteractionProfileAgentAssociationQueries interface {
	FindMemoryInteractionProfileAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*MemoryInteractionProfileAgentAssociation, error)
	FindMemoryInteractionProfilesForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*MemoryInteractionProfile, error)
	DeleteMemoryInteractionProfileAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) error
	DeleteMemoryInteractionProfileAgentAssociationsByProfile(ctx context.Context, memoryInteractionProfileID MemoryInteractionProfileID) error
}

type SortColumn int

const (
	SortColumnName SortColumn = iota + 1
	SortColumnCreatedAt
)

func (o SortColumn) SQLText(mode string) string {
	switch o {
	case SortColumnCreatedAt:
		return "(CONCAT(created_at, ':', CAST(id AS varchar)))"
	case SortColumnName:
		return "(CONCAT(name, ':', CAST(id AS varchar)))"
	default:
		return "id"
	}
}

// ParticleArtifact is an uploaded .particle tarball, identified by an opaque
// ID, kept in the blob BlobID names. Many artifacts can be stored; not all are
// referenced by an install.
type ParticleArtifact struct {
	ID           ParticleArtifactID `modelg:"pk,computed"`
	Name         string             `modelg:"immutable"`
	Version      string             `modelg:"immutable"`
	ManifestJSON []byte             `modelg:"immutable"`
	BlobID       BlobID             `modelg:"immutable"`
	// ArtifactSHA256 is the hex SHA-256 digest of the tarball, written when
	// the artifact is uploaded.
	ArtifactSHA256 string    `modelg:"immutable" db:"artifact_sha256"`
	CreatedAt      time.Time `modelg:"computed"`
}

type particleArtifactQueries interface {
	DeleteOrphanParticleArtifactsOlderThan(ctx context.Context, threshold time.Time) ([]ParticleArtifactID, error)
}

// InstalledParticle is a user-controlled install with a user-chosen unique
// name. Always active — there is no disabled state. The active artifact is
// mandatory: an install cannot exist without one.
type InstalledParticle struct {
	ID                       InstalledParticleID `modelg:"pk,computed"`
	Name                     string
	ActiveArtifactID         ParticleArtifactID
	AcceptedCapabilitiesJSON []byte
	KvWorkspaceID            optional.Optional[WorkspaceID] `db:"kv_workspace_id"`
	CreatedAt                time.Time                      `modelg:"computed"`
	UpdatedAt                time.Time                      `modelg:"computed"`
}

type installedParticleQueries interface {
	GetInstalledParticleByName(ctx context.Context, name string) (*InstalledParticle, error)
	FindAllInstalledParticles(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[InstalledParticle, string], error)
	FindAllInstalledParticlesCount(ctx context.Context, query optional.Optional[string]) (int, error)
	GetInstalledParticleAgentCount(ctx context.Context, installedParticleID InstalledParticleID) (int, error)
}

type ParticleAgentAssociation struct {
	ID                  ParticleAgentAssociationID       `modelg:"pk,computed"`
	AgentVersionID      AgentVersionID                   `modelg:"immutable"`
	InstalledParticleID InstalledParticleID              `modelg:"immutable"`
	ToolFilter          *InstalledParticleToolFilterSpec `modelg:"converter:json"`
	CreatedAt           time.Time                        `modelg:"computed"`
	UpdatedAt           time.Time                        `modelg:"computed"`
}

// InstalledParticleToolFilterType selects which subset of an installed
// particle's tools is exposed to an agent through a particular association.
// Mirrors McpConnectionToolFilterType.
type InstalledParticleToolFilterType int

const (
	InstalledParticleToolFilterTypeNone InstalledParticleToolFilterType = iota
	InstalledParticleToolFilterTypeList
	InstalledParticleToolFilterTypePattern
)

type InstalledParticleToolFilterSpec struct {
	FilterType  InstalledParticleToolFilterType `json:"filterType"`
	ToolList    []string                        `json:"toolList"`
	ToolPattern string                          `json:"toolPattern"`
}

type particleAgentAssociationQueries interface {
	FindParticleAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*ParticleAgentAssociation, error)
	DeleteParticleAgentAssociationsByInstalledParticle(ctx context.Context, installedParticleID InstalledParticleID) error
}

// RouteSegment is one share of a route's traffic.
//
// Weight is a percentage and a route's segments add up to 100. Zero is a valid
// weight and means the segment takes no traffic, which is how a version stays named
// in a route without being served.
type RouteSegment struct {
	// MeshVersionID is unset for the draft.
	MeshVersionID optional.Optional[MeshVersionID]
	Weight        int
}

type Route struct {
	ID          RouteID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]
	MeshID      MeshID         `modelg:"immutable"`
	Segments    []RouteSegment `modelg:"converter:json"`
	CreatedAt   time.Time      `modelg:"computed"`
	UpdatedAt   time.Time      `modelg:"computed"`
}

type routeQueries interface {
	Get(ctx context.Context, id RouteID) (*Route, error)
	FindByMesh(ctx context.Context, meshID MeshID) ([]*Route, error)
	Create(ctx context.Context, params *RouteCreateParams) (*Route, error)
	Update(ctx context.Context, id RouteID, params *RouteUpdateParams) (*Route, error)
	Delete(ctx context.Context, id RouteID) error
	FindAll(ctx context.Context, meshID optional.Optional[MeshID], params *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Route, string], error)
	FindAllCount(ctx context.Context, meshID optional.Optional[MeshID], query optional.Optional[string]) (int, error)
}

// TaskDefinition is an author-defined task an agent can send to the user.
// Each definition carries an input schema (what the agent fills in when
// invoking the task as a tool) and an output schema (what the user fills in
// when completing it). One task definition is reusable across agents and
// meshes via task_agent_association rows.
type TaskDefinition struct {
	ID                TaskDefinitionID `modelg:"pk,computed"`
	Name              string
	Description       string
	InputMessageType  *serializable.TMap
	OutputMessageType *serializable.TMap
	CreatedAt         time.Time `modelg:"computed"`
	UpdatedAt         time.Time `modelg:"computed"`
}

// TaskDefinitionUIForm is a UI a client can show to complete a task, such as
// an A2UI surface. Type names the kind of UI, and Definition is its source in
// the shape that type defines. A task definition has at most one form of each
// type.
type TaskDefinitionUIForm struct {
	ID               TaskDefinitionUIFormID `modelg:"pk,computed"`
	TaskDefinitionID TaskDefinitionID       `modelg:"immutable"`
	Type             string                 `modelg:"immutable"`
	Definition       string                 `modelg:"immutable"`
	CreatedAt        time.Time              `modelg:"computed"`
	UpdatedAt        time.Time              `modelg:"computed"`
}

type taskDefinitionUIFormQueries interface {
	FindTaskDefinitionUIFormsForTaskDefinition(ctx context.Context, taskDefinitionID TaskDefinitionID) ([]*TaskDefinitionUIForm, error)
	DeleteTaskDefinitionUIFormsForTaskDefinition(ctx context.Context, taskDefinitionID TaskDefinitionID) error
}

type taskDefinitionQueries interface {
	GetTaskDefinitionByName(ctx context.Context, name string) (*TaskDefinition, error)
	FindAllTaskDefinitions(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[TaskDefinition, string], error)
	FindAllTaskDefinitionsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	GetTaskDefinitionAgentCount(ctx context.Context, taskDefinitionID TaskDefinitionID) (int, error)
	FindTaskDefinitionsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*TaskDefinition, error)
}

// TaskAgentAssociation links a TaskDefinition to an AgentVersion, exposing
// the task as a tool the agent can invoke.
type TaskAgentAssociation struct {
	ID               TaskAgentAssociationID `modelg:"pk,computed"`
	AgentVersionID   AgentVersionID         `modelg:"immutable"`
	TaskDefinitionID TaskDefinitionID       `modelg:"immutable"`
	CreatedAt        time.Time              `modelg:"computed"`
	UpdatedAt        time.Time              `modelg:"computed"`
}

type taskAgentAssociationQueries interface {
	FindTaskAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*TaskAgentAssociation, error)
	DeleteTaskAgentAssociationsByTaskDefinition(ctx context.Context, taskDefinitionID TaskDefinitionID) error
}

// Skill is a set of instructions an agent loads when a task calls for them,
// with the files those instructions refer to. It comes from an uploaded skill
// folder, whose files are SkillFiles as they were written, SKILL.md among
// them. DeclaredName and Description are read from the front matter of that
// SKILL.md, and Instructions from the rest of it.
//
// Name is the skill's own name here, unique across skills, so two skills can
// come from folders that declare the same name. The agent sees DeclaredName.
type Skill struct {
	ID           SkillID `modelg:"pk,computed"`
	Name         string
	DeclaredName string
	Description  string
	Instructions string
	CreatedAt    time.Time `modelg:"computed"`
	UpdatedAt    time.Time `modelg:"computed"`
}

// SkillFile is one file of a skill, as it was written. Path is relative to the
// skill folder, such as "SKILL.md" or "reference/forms.md". Its content is
// kept in the blob BlobID names, and read only for the file an agent or a
// client asks for. Size is the length of the content in bytes.
type SkillFile struct {
	ID      SkillFileID `modelg:"pk,computed"`
	SkillID SkillID     `modelg:"immutable"`
	Path    string      `modelg:"immutable"`
	// BlobID is changed only by UpsertSkillFile, which gives the file a new
	// blob.
	BlobID    BlobID    `modelg:"immutable"`
	Size      int64     `modelg:"computed"`
	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type skillFileQueries interface {
	FindSkillFilesForSkill(ctx context.Context, skillID SkillID) ([]*SkillFile, error)
	FindSkillFilesForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*SkillFile, error)
	GetSkillFileByPath(ctx context.Context, skillID SkillID, path string) (*SkillFile, error)
	DeleteSkillFilesForSkill(ctx context.Context, skillID SkillID) error
	UpsertSkillFile(ctx context.Context, skillID SkillID, path string, blobID BlobID) error
	DeleteSkillFileByPath(ctx context.Context, skillID SkillID, path string) error
}

// A Blob is the record of content a particle artifact, a webhook handler
// artifact or a skill file owns: the content itself when it is small, else the
// key it is kept under in the blob store. Deleting a blob with a key queues the
// key, as a BlobPendingDelete, for the content to be deleted from the blob
// store.
type Blob struct {
	ID        BlobID `modelg:"pk,computed"`
	Size      int64
	Data      optional.Optional[[]byte]
	BlobKey   optional.Optional[string]
	CreatedAt time.Time `modelg:"computed"`
}

// A BlobPendingDelete is a key whose content is queued to be deleted from the
// blob store.
type BlobPendingDelete struct {
	ID       int64
	BlobKey  string
	Attempts int
}

type blobQueries interface {
	createBlob(ctx context.Context, size int64, data optional.Optional[[]byte], blobKey optional.Optional[string]) (BlobID, error)
	getBlob(ctx context.Context, id BlobID) (*Blob, error)
	findBlobsPendingDelete(ctx context.Context, retryAfter time.Time, limit int) ([]*BlobPendingDelete, error)
	deleteBlobPendingDeletes(ctx context.Context, ids modelg.InValues) error
	markBlobPendingDeletesFailed(ctx context.Context, ids modelg.InValues, lastError string) error
}

type skillQueries interface {
	GetSkillByName(ctx context.Context, name string) (*Skill, error)
	CopySkill(ctx context.Context, id SkillID, name string) (*Skill, error)
	FindSkillsSharingAgentVersionsWithDeclaredName(ctx context.Context, skillID SkillID, declaredName string) ([]*Skill, error)
	FindAllSkills(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Skill, string], error)
	FindAllSkillsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	GetSkillAgentCount(ctx context.Context, skillID SkillID) (int, error)
	FindSkillsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*Skill, error)
}

// SkillAgentAssociation gives an AgentVersion a Skill to load.
type SkillAgentAssociation struct {
	ID             SkillAgentAssociationID `modelg:"pk,computed"`
	AgentVersionID AgentVersionID          `modelg:"immutable"`
	SkillID        SkillID                 `modelg:"immutable"`
	CreatedAt      time.Time               `modelg:"computed"`
	UpdatedAt      time.Time               `modelg:"computed"`
}

type skillAgentAssociationQueries interface {
	FindSkillAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*SkillAgentAssociation, error)
}

// WorkspaceScope discriminates a workspace's lifetime/visibility.
type WorkspaceScope int

const (
	WorkspaceScopeGlobal       WorkspaceScope = 1
	WorkspaceScopeConversation WorkspaceScope = 2
)

// Workspace is a named, scoped persistent store a particle install binds
// to. It owns a KV (rows in workspace_kv) and an fs.FS (subdirectory
// under the filestore root).
type Workspace struct {
	ID        WorkspaceID `modelg:"pk,computed"`
	Name      string
	Scope     WorkspaceScope `modelg:"immutable"`
	CreatedAt time.Time      `modelg:"computed"`
	UpdatedAt time.Time      `modelg:"computed"`
}

type workspaceQueries interface {
	GetWorkspaceByName(ctx context.Context, name string) (*Workspace, error)
	FindAllWorkspaces(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Workspace, string], error)
	FindAllWorkspacesCount(ctx context.Context, query optional.Optional[string]) (int, error)
	FindWorkspacesByIDs(ctx context.Context, ids []WorkspaceID) ([]*Workspace, error)
}

// InstalledParticleMount maps one mount_name (matching a manifest
// entry in Capabilities.Filesystem.Mounts) to the workspace whose
// fs.FS the particle sees at that mount. N per install, keyed by
// mount_name; the same workspace may appear under several names.
type InstalledParticleMount struct {
	ID                  InstalledParticleMountID `modelg:"pk,computed"`
	InstalledParticleID InstalledParticleID      `modelg:"immutable"`
	MountName           string                   `modelg:"immutable"`
	WorkspaceID         WorkspaceID
	CreatedAt           time.Time `modelg:"computed"`
	UpdatedAt           time.Time `modelg:"computed"`
}

type installedParticleMountQueries interface {
	FindInstalledParticleMountsForInstall(ctx context.Context, installedParticleID InstalledParticleID) ([]*InstalledParticleMount, error)
	FindInstalledParticleMountsByWorkspace(ctx context.Context, workspaceID WorkspaceID) ([]*InstalledParticleMount, error)
	DeleteInstalledParticleMountsForInstall(ctx context.Context, installedParticleID InstalledParticleID) error
}

// WorkspacePendingDelete is a queued cleanup for a deleted workspace. A
// trigger queues each workspace deleted. The workspace row is already deleted
// when the worker reads this; the snapshotted id+scope is enough to derive
// the KV namespace prefix and the fs subpath.
type WorkspacePendingDelete struct {
	ID            WorkspacePendingDeleteID `modelg:"pk,computed"`
	WorkspaceID   WorkspaceID              `modelg:"immutable"`
	Scope         WorkspaceScope           `modelg:"immutable"`
	EnqueuedAt    time.Time                `modelg:"computed"`
	LastAttemptAt optional.Optional[time.Time]
	Attempts      int
	LastError     optional.Optional[string]
}

type workspacePendingDeleteQueries interface {
	ClaimWorkspacePendingDeletes(ctx context.Context, retryAfter time.Time, maxAttempts int, limit int) ([]*WorkspacePendingDelete, error)
	MarkWorkspacePendingDeleteFailed(ctx context.Context, id WorkspacePendingDeleteID, lastError string) error
}

// AccessPoint is a configured way into meshes for callers who sign in with a
// token rather than an API key. It names the meshes and routes its callers may
// use, the tags they carry, and the issuers whose tokens it accepts.
type AccessPoint struct {
	ID          AccessPointID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]

	// Tags are carried by every caller through the access point.
	Tags []*common.Tag `modelg:"converter:json"`

	// AuthorizationServerURL is advertised to MCP clients as where to log in.
	// It is set on its own rather than taken from a trusted issuer, because a
	// provider's metadata location and the iss in its tokens often differ.
	AuthorizationServerURL optional.Optional[string]

	// ClientTokenLifetimeSeconds is how long a token issued to a client lasts.
	ClientTokenLifetimeSeconds int

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type accessPointQueries interface {
	CreateAccessPoint(ctx context.Context, params *AccessPointCreateParams) (*AccessPoint, error)
	UpdateAccessPoint(ctx context.Context, id AccessPointID, params *AccessPointUpdateParams) (*AccessPoint, error)
	GetAccessPoint(ctx context.Context, id AccessPointID) (*AccessPoint, error)
	DeleteAccessPoint(ctx context.Context, id AccessPointID) error
	FindAllAccessPoints(ctx context.Context, params *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[AccessPoint, string], error)
	FindAllAccessPointsCount(ctx context.Context, query optional.Optional[string]) (int, error)
	FindAccessPointIDs(ctx context.Context) ([]AccessPointID, error)

	// LockAccessPoint takes a write lock on the access point's row, so two
	// writers that change what belongs to it, such as its signing keys, take
	// turns. It changes nothing.
	LockAccessPoint(ctx context.Context, id AccessPointID) error
}

// AccessPointIssuer is an issuer whose tokens an access point accepts. Exactly
// one of JwksURL and JWKS is set.
type AccessPointIssuer struct {
	ID            AccessPointIssuerID `modelg:"pk,computed"`
	AccessPointID AccessPointID       `modelg:"immutable"`

	// Issuer is the iss a token from this issuer carries.
	Issuer string

	// Audience, when set, must be in a token's aud. When it is unset, aud is
	// not checked.
	Audience optional.Optional[string]

	// JwksURL is where the issuer publishes its key set.
	JwksURL optional.Optional[string]

	// JWKS is a key set uploaded for an issuer that publishes none, such as a
	// backend that signs tokens for its own users.
	JWKS optional.Optional[json.RawMessage] `modelg:"converter:json"`

	CreatedAt time.Time `modelg:"computed"`
}

type accessPointIssuerQueries interface {
	CreateAccessPointIssuer(ctx context.Context, accessPointID AccessPointID, issuer string, audience optional.Optional[string], jwksURL optional.Optional[string], jwks optional.Optional[json.RawMessage]) (*AccessPointIssuer, error)
	FindAccessPointIssuers(ctx context.Context, accessPointID AccessPointID) ([]*AccessPointIssuer, error)
	DeleteAccessPointIssuers(ctx context.Context, accessPointID AccessPointID) error
}

// AccessPointClient is a caller that signs in with a client ID and a secret and
// gets a token from the access point. A client can hold several secrets, so a
// secret can be replaced without changing the client ID or its claims.
type AccessPointClient struct {
	ID            AccessPointClientID `modelg:"pk,computed"`
	AccessPointID AccessPointID       `modelg:"immutable"`
	ClientID      string              `modelg:"immutable"`
	Name          string

	// Claims are copied into every token the client gets.
	Claims json.RawMessage `modelg:"converter:json"`

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type accessPointClientQueries interface {
	createAccessPointClient(ctx context.Context, accessPointID AccessPointID, clientID string, name string, claims json.RawMessage) (*AccessPointClient, error)
	UpdateAccessPointClient(ctx context.Context, id AccessPointClientID, name optional.Optional[string], claims optional.Optional[json.RawMessage]) (*AccessPointClient, error)
	GetAccessPointClient(ctx context.Context, id AccessPointClientID) (*AccessPointClient, error)
	GetAccessPointClientByClientID(ctx context.Context, accessPointID AccessPointID, clientID string) (*AccessPointClient, error)
	FindAccessPointClients(ctx context.Context, accessPointID AccessPointID) ([]*AccessPointClient, error)
	DeleteAccessPointClient(ctx context.Context, id AccessPointClientID) error
}

// AccessPointClientSecret is one secret of a client. Only its hash is stored.
type AccessPointClientSecret struct {
	ID AccessPointClientSecretID `modelg:"pk,computed"`
	// AccessPointClientID is unset until a client takes this secret. An
	// unattached secret signs nothing in, because a sign-in finds secrets
	// through their client.
	//
	// That is what lets a secret be made before the client it is for has been
	// saved, so it can be shown when it is asked for rather than after a save.
	AccessPointClientID optional.Optional[AccessPointClientID]
	SecretHash          []byte `modelg:"immutable"`
	ExpiresAt           optional.Optional[time.Time]
	LastUsedAt          optional.Optional[time.Time]
	CreatedAt           time.Time `modelg:"computed"`
}

type accessPointClientSecretQueries interface {
	createAccessPointClientSecret(ctx context.Context, accessPointClientID optional.Optional[AccessPointClientID], secretHash []byte, expiresAt optional.Optional[time.Time]) (*AccessPointClientSecret, error)
	GetAccessPointClientSecret(ctx context.Context, id AccessPointClientSecretID) (*AccessPointClientSecret, error)
	FindAccessPointClientSecrets(ctx context.Context, accessPointClientID AccessPointClientID) ([]*AccessPointClientSecret, error)
	DeleteAccessPointClientSecret(ctx context.Context, id AccessPointClientSecretID) error
	TouchAccessPointClientSecret(ctx context.Context, id AccessPointClientSecretID, lastUsedAt time.Time) error

	// AttachAccessPointClientSecret claims an unattached secret for a client.
	// It matches only a secret nothing has claimed, so attaching cannot move a
	// secret from one client to another.
	AttachAccessPointClientSecret(ctx context.Context, id AccessPointClientSecretID, accessPointClientID AccessPointClientID) (AccessPointClientSecretID, error)

	// DeleteUnattachedAccessPointClientSecrets discards secrets nothing
	// claimed, for the form that was filled in and then abandoned.
	DeleteUnattachedAccessPointClientSecrets(ctx context.Context, createdBefore time.Time) error
}

// AccessPointClientRedirectUri is a URI the access point's authorization
// endpoint may send a client back to with a code. A client with none can't
// use the authorization code flow.
type AccessPointClientRedirectUri struct {
	ID                  AccessPointClientRedirectUriID `modelg:"pk,computed"`
	AccessPointClientID AccessPointClientID            `modelg:"immutable"`
	URI                 string                         `modelg:"immutable"`
	CreatedAt           time.Time                      `modelg:"computed"`
}

type accessPointClientRedirectUriQueries interface {
	CreateAccessPointClientRedirectUri(ctx context.Context, accessPointClientID AccessPointClientID, uri string) (*AccessPointClientRedirectUri, error)
	FindAccessPointClientRedirectUris(ctx context.Context, accessPointClientID AccessPointClientID) ([]*AccessPointClientRedirectUri, error)
	DeleteAccessPointClientRedirectUris(ctx context.Context, accessPointClientID AccessPointClientID) error
}

// Boundary is a set of rules that decide what callers may do with the meshes
// and access points it is attached to, and of modifications that set things on
// what they do. Its rules and modifications are BoundaryRule and
// BoundaryModification rows.
type Boundary struct {
	ID          BoundaryID `modelg:"pk,computed"`
	Name        string
	Description optional.Optional[string]
	// ReportOnly makes every rule of the boundary report what it would
	// refuse, rather than refuse it.
	ReportOnly bool

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type boundaryQueries interface {
	CreateBoundary(ctx context.Context, name string, description optional.Optional[string], reportOnly bool) (*Boundary, error)
	UpdateBoundary(ctx context.Context, id BoundaryID, name string, description optional.Optional[string], reportOnly bool) (*Boundary, error)
	GetBoundary(ctx context.Context, id BoundaryID) (*Boundary, error)
	DeleteBoundary(ctx context.Context, id BoundaryID) error
	FindAllBoundaries(ctx context.Context, params *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[Boundary, string], error)
	FindAllBoundariesCount(ctx context.Context, query optional.Optional[string]) (int, error)

	// FindMeshBoundaries and FindAccessPointBoundaries return the boundaries
	// attached to a mesh or an access point, by name.
	FindMeshBoundaries(ctx context.Context, meshID MeshID) ([]*Boundary, error)
	FindAccessPointBoundaries(ctx context.Context, accessPointID AccessPointID) ([]*Boundary, error)

	// FindBoundaryMeshIDs and FindBoundaryAccessPointIDs return what a boundary is
	// attached to.
	FindBoundaryMeshIDs(ctx context.Context, boundaryID BoundaryID) ([]MeshID, error)
	FindBoundaryAccessPointIDs(ctx context.Context, boundaryID BoundaryID) ([]AccessPointID, error)

	DetachMeshBoundaries(ctx context.Context, meshID MeshID) error
	AttachMeshBoundary(ctx context.Context, meshID MeshID, boundaryID BoundaryID) error
	DetachAccessPointBoundaries(ctx context.Context, accessPointID AccessPointID) error
	AttachAccessPointBoundary(ctx context.Context, accessPointID AccessPointID, boundaryID BoundaryID) error
}

// BoundaryRule is one rule of a boundary. Position orders a boundary's rules
// as they were written. An unset WhenExpression is one the rule leaves out.
type BoundaryRule struct {
	ID             BoundaryRuleID            `modelg:"pk,computed"`
	BoundaryID     BoundaryID                `modelg:"immutable"`
	Position       int                       `modelg:"immutable"`
	Name           string                    `modelg:"immutable"`
	Action         string                    `modelg:"immutable"`
	WhenExpression optional.Optional[string] `modelg:"immutable"`
	Effect         string                    `modelg:"immutable"`
	Message        optional.Optional[string] `modelg:"immutable"`
	ReportOnly     bool                      `modelg:"immutable"`
}

type boundaryRuleQueries interface {
	CreateBoundaryRule(ctx context.Context, boundaryID BoundaryID, position int, name string, action string, whenExpression optional.Optional[string], effect string, message optional.Optional[string], reportOnly bool) (*BoundaryRule, error)
	FindBoundaryRules(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryRule, error)
	DeleteBoundaryRules(ctx context.Context, boundaryID BoundaryID) error
}

// BoundaryModification is one modification of a boundary. Position orders a
// boundary's modifications as they were written, which is the order they are
// made in. An unset WhenExpression is one the modification leaves out.
type BoundaryModification struct {
	ID                   BoundaryModificationID    `modelg:"pk,computed"`
	BoundaryID           BoundaryID                `modelg:"immutable"`
	Position             int                       `modelg:"immutable"`
	Name                 string                    `modelg:"immutable"`
	Action               string                    `modelg:"immutable"`
	WhenExpression       optional.Optional[string] `modelg:"immutable"`
	SetTracingExpression optional.Optional[string] `modelg:"immutable"`
}

type boundaryModificationQueries interface {
	CreateBoundaryModification(ctx context.Context, boundaryID BoundaryID, position int, name string, action string, whenExpression optional.Optional[string], setTracingExpression optional.Optional[string]) (*BoundaryModification, error)
	FindBoundaryModifications(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryModification, error)
	DeleteBoundaryModifications(ctx context.Context, boundaryID BoundaryID) error
}

// BoundaryModificationSetTag is a tag a modification sets, with the
// expression that gives its values.
type BoundaryModificationSetTag struct {
	ID             BoundaryModificationSetTagID `modelg:"pk,computed"`
	ModificationID BoundaryModificationID       `modelg:"immutable"`
	Name           string                       `modelg:"immutable"`
	Expression     string                       `modelg:"immutable"`
}

type boundaryModificationSetTagQueries interface {
	CreateBoundaryModificationSetTag(ctx context.Context, modificationID BoundaryModificationID, name string, expression string) (*BoundaryModificationSetTag, error)
	FindBoundaryModificationSetTags(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryModificationSetTag, error)
}

// BoundaryModificationSetArgument is a tool call argument a modification
// sets, with the expression that gives its value.
type BoundaryModificationSetArgument struct {
	ID             BoundaryModificationSetArgumentID `modelg:"pk,computed"`
	ModificationID BoundaryModificationID            `modelg:"immutable"`
	Name           string                            `modelg:"immutable"`
	Expression     string                            `modelg:"immutable"`
}

type boundaryModificationSetArgumentQueries interface {
	CreateBoundaryModificationSetArgument(ctx context.Context, modificationID BoundaryModificationID, name string, expression string) (*BoundaryModificationSetArgument, error)
	FindBoundaryModificationSetArguments(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryModificationSetArgument, error)
}
