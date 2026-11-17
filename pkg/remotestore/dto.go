package remotestore

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/optional"
)

type McpConnection struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	TransportType McpConnectionTransportType `json:"transport"`
	TransportInfo json.RawMessage            `json:"transport_info"`
	CreatedAt     time.Time                  `json:"created_at"`
	UpdatedAt     time.Time                  `json:"updated_at"`
}

type McpConnectionTransportType string

const (
	McpConnectionTransportTypeTunnel McpConnectionTransportType = "tunnel"
	McpConnectionTransportTypeStdio  McpConnectionTransportType = "stdio"
	McpConnectionTransportTypeHTTP   McpConnectionTransportType = "http"
)

type McpConnectionTransportTunnel struct{}

// McpConnectionSubscription is a named set of selection criteria over
// conversation tags, deciding which relay serves which conversation.
type McpConnectionSubscription struct {
	ID       string                               `json:"id"`
	Name     string                               `json:"name"`
	Criteria []McpConnectionSubscriptionCriterion `json:"criteria"`
}

// TunnelKeyPresentation is a credential a relay presented, for the configuration
// server to check.
//
// The engine sends what it was given rather than holding a copy of the keys: it
// has no way to verify a secret against a hash it should never see, and the
// server that issued the credential is the one that can say whether it is good.
type TunnelKeyPresentation struct {
	KeyID  string `json:"kid"`
	Secret string `json:"secret"`
}

// TunnelKey is what a presented credential resolved to. It carries no secret and
// no hash.
type TunnelKey struct {
	ID             string `json:"id"`
	ConnectionID   string `json:"connection_id"`
	SubscriptionID string `json:"subscription_id"`
	Label          string `json:"label,omitempty"`
}

// TunnelKeyStatus answers whether an already-resolved key is still usable, which
// is what the dispatch-time revocation check asks.
type TunnelKeyStatus struct {
	Valid bool `json:"valid"`
}

// TunnelKeyUse records that a key was used. It is advisory.
type TunnelKeyUse struct {
	At time.Time `json:"at"`
}

// McpConnectionSubscriptionCriterion is one tag a conversation must carry.
type McpConnectionSubscriptionCriterion struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type McpConnectionTransportStdio struct {
	Command     string   `json:"command"`
	Arguments   []string `json:"arguments"`
	Environment []string `json:"environment"`
}

type McpConnectionTransportHTTP struct {
	URL                string                          `json:"url"`
	AuthenticationType McpConnectionAuthenticationType `json:"authentication_type"`
	// Headers are sent on every request in addition to whatever the
	// authentication supplies.
	Headers []McpConnectionHTTPHeader `json:"headers,omitempty"`
}

// McpConnectionHTTPHeader is one configured header on an HTTP MCP connection.
type McpConnectionHTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type McpConnectionAuthenticationType string

const (
	McpConnectionAuthenticationTypeOAuthClientCredentials McpConnectionAuthenticationType = "oauth_client_credentials"
	McpConnectionAuthenticationTypeOAuthAuthorizationCode McpConnectionAuthenticationType = "oauth_authorization_code"
	McpConnectionAuthenticationTypeBasic                  McpConnectionAuthenticationType = "basic"
	McpConnectionAuthenticationTypeHeaders                McpConnectionAuthenticationType = "headers"
)

type MeshVersionInfo struct {
	MeshID              string                `json:"mesh_id"`
	MeshVersionID       string                `json:"mesh_version_id"`
	Agents              []*AgentVersionInfo   `json:"agents"`
	Inputs              []*InputInfo          `json:"inputs"`
	Links               []*LinkInfo           `json:"links"`
	ModelSelectionRules []*ModelSelectionRule `json:"model_selection_rules"`
}

type AgentVersionInfo struct {
	AgentVersionID     string                          `json:"agent_version_id"`
	Identity           string                          `json:"identity"`
	TaskInstructions   string                          `json:"task_instructions"`
	Tags               map[string]string               `json:"tags"`
	ModelComplexity    ModelComplexityType             `json:"model_complexity"`
	InputMessageType   json.RawMessage                 `json:"input_message_type"`
	McpConnections     []*McpConnectionAssociationInfo `json:"mcp_connections"`
	Particles          []*ParticleAgentAssociationInfo `json:"particles"`
	Tasks              []*TaskDefinitionInfo           `json:"tasks"`
	Skills             []*SkillInfo                    `json:"skills,omitempty"`
	SendThinkingToUser optional.Optional[bool]         `json:"send_thinking_to_user"`
	SendMessagesToUser optional.Optional[bool]         `json:"send_messages_to_user"`

	// MemoryProfiles are the memory interaction profiles for this agent. They
	// apply where the mesh has a memory store attached, and contribute nothing
	// where it has none.
	MemoryProfiles []*MemoryInteractionProfileInfo `json:"memory_profiles,omitempty"`
}

// MemoryInteractionProfileInfo is one memory interaction profile of an agent,
// as the cloud returns it. The nested documents are the same ones the
// configuration database holds, so they pass through unchanged.
type MemoryInteractionProfileInfo struct {
	MemoryInteractionProfileID string `json:"memory_interaction_profile_id"`
	Name                       string `json:"name"`

	ConversationHistory *memory.ConversationHistoryInjection `json:"conversation_history,omitempty"`
	ContextInjections   []memory.ContextInjection            `json:"context_injections,omitempty"`
	QueryTools          []memory.QueryTool                   `json:"query_tools,omitempty"`
	WriteTools          []memory.WriteTool                   `json:"write_tools,omitempty"`
	AllowExpansion      bool                                 `json:"allow_expansion"`
}

type TaskDefinitionInfo struct {
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	InputMessageType  json.RawMessage   `json:"input_message_type"`
	OutputMessageType json.RawMessage   `json:"output_message_type"`
	UIForms           []*TaskUIFormInfo `json:"ui_forms,omitempty"`
}

// TaskUIFormInfo is one UI form of a task definition: a UI a client can show to
// complete the task. Definition is its source, in the shape its type defines.
type TaskUIFormInfo struct {
	Type       string `json:"type"`
	Definition string `json:"definition"`
}

// SkillInfo is one skill of an agent. It names the skill's files without their
// content, which the runtime reads from /skills/{skill_id}/file when an agent
// asks for a file.
//
// Name is the name the skill's SKILL.md declares, which the agent knows it by.
type SkillInfo struct {
	SkillID      string   `json:"skill_id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Instructions string   `json:"instructions"`
	FilePaths    []string `json:"file_paths,omitempty"`
}

// SkillFileInfo is one file of a skill, as /skills/{skill_id}/file?path={path}
// returns it. The endpoint answers 404 when the skill has no file at the path.
// SkillFileInfo is one file of a skill: at most its first skill.MaxFileSize
// bytes, and its size.
type SkillFileInfo struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// Size is left out by a server older than the limit on what is read of a
	// file, which sent the whole file.
	Size int64 `json:"size,omitempty"`
}

type ModelComplexityType string

const (
	ModelComplexityTypeLow    ModelComplexityType = "low"
	ModelComplexityTypeMedium ModelComplexityType = "medium"
	ModelComplexityTypeHigh   ModelComplexityType = "high"
)

func FromModelComplexity(complexity model.Complexity) ModelComplexityType {
	switch complexity {
	case model.ComplexityLow:
		return ModelComplexityTypeLow
	case model.ComplexityMedium:
		return ModelComplexityTypeMedium
	case model.ComplexityHigh:
		return ModelComplexityTypeHigh
	default:
		return "" // Invalid complexity, return empty string
	}
}

func (m ModelComplexityType) ToModelComplexity() model.Complexity {
	switch m {
	case ModelComplexityTypeLow:
		return model.ComplexityLow
	case ModelComplexityTypeMedium:
		return model.ComplexityMedium
	case ModelComplexityTypeHigh:
		return model.ComplexityHigh
	default:
		return 0
	}
}

func (m *ModelComplexityType) UnmarshalJSON(data []byte) error {
	var complexity string
	if err := json.Unmarshal(data, &complexity); err != nil {
		return err
	}

	switch complexity {
	case "low":
		*m = ModelComplexityTypeLow
	case "medium":
		*m = ModelComplexityTypeMedium
	case "high":
		*m = ModelComplexityTypeHigh
	default:
		return fmt.Errorf("invalid model complexity type: %s", complexity)
	}
	return nil
}

type McpConnectionAssociationInfo struct {
	McpConnectionID string `json:"mcp_connection_id"`
	// McpConnectionName is the connection's name, as boundary rules see it.
	McpConnectionName string                                    `json:"mcp_connection_name"`
	FilterType        configuration.McpConnectionToolFilterType `json:"tool_filter_type"`
	ToolNames         []string                                  `json:"tool_names,omitempty"`
	ToolNamePattern   string                                    `json:"tool_name_pattern,omitempty"`
}

// ParticleArtifactInfo is the wire metadata for a particle artifact. The
// .particle tarball bytes themselves come from a separate
// /particle_artifacts/{id}/bytes endpoint to keep this JSON small and
// cache-friendly.
//
// BytesSHA256 is the lowercase-hex sha256 of the tarball bytes. The cloud
// computes it once at upload; the mesh uses it as the content-addressable
// cache key (avoids redownloading bytes already on local disk) and verifies
// it after every byte fetch to detect transport or storage corruption.
type ParticleArtifactInfo struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Version      string          `json:"version"`
	ManifestJSON json.RawMessage `json:"manifest_json"`
	BytesSHA256  string          `json:"bytes_sha256"`
	CreatedAt    time.Time       `json:"created_at"`
}

// InstalledParticleInfo describes a user-installed particle. ActiveArtifactID
// points at a ParticleArtifactInfo the runtime must fetch separately at
// tool-dispatch time.
type InstalledParticleInfo struct {
	ID                       string          `json:"id"`
	Name                     string          `json:"name"`
	ActiveArtifactID         string          `json:"active_artifact_id"`
	AcceptedCapabilitiesJSON json.RawMessage `json:"accepted_capabilities_json"`
	CreatedAt                time.Time       `json:"created_at"`
	UpdatedAt                time.Time       `json:"updated_at"`
}

// ParticleAgentAssociationInfo is the embed in AgentVersionInfo describing
// which installed particles an agent version uses, with tool-level
// selection.
type ParticleAgentAssociationInfo struct {
	InstalledParticleID string `json:"installed_particle_id"`
	// InstalledParticleName is the installed particle's name, as boundary
	// rules see it.
	InstalledParticleName string                                        `json:"installed_particle_name"`
	FilterType            configuration.InstalledParticleToolFilterType `json:"tool_filter_type"`
	ToolNames             []string                                      `json:"tool_names,omitempty"`
	ToolNamePattern       string                                        `json:"tool_name_pattern,omitempty"`
}

// InstalledParticleMountInfo is one mount entry in the cloud DTO.
type InstalledParticleMountInfo struct {
	MountName string        `json:"mount_name"`
	Workspace WorkspaceInfo `json:"workspace"`
}

// InstalledParticleMountsInfo is the cloud response to GET
// /installed_particles/{id}/mounts. It carries the resolved kv +
// mount workspace wiring the executor needs to dispatch any tool
// call on this install, with each workspace's configuration, so the
// mesh needs no further request. KvWorkspace is nil when the install
// has no kv binding — a normal state for particles whose manifest
// doesn't grant the KV capability; omitempty keeps the empty case off
// the wire.
type InstalledParticleMountsInfo struct {
	KvWorkspace *WorkspaceInfo               `json:"kv_workspace,omitempty"`
	Mounts      []InstalledParticleMountInfo `json:"mounts,omitempty"`
}

// WorkspaceInfo is the cloud response shape for the workspace CRUD
// endpoints. Scope is the integer-encoded configuration.WorkspaceScope.
type WorkspaceInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Scope int    `json:"scope"`
}

type InputInfo struct {
	InputID     string                 `json:"input_id"`
	Name        string                 `json:"name"`
	Responses   []*ResponseMessageType `json:"responses"`
	TargetAgent string                 `json:"target_agent"`
}

type LinkInfo struct {
	LinkID           string                 `json:"link_id"`
	Name             string                 `json:"name"`
	Description      string                 `json:"description"`
	SourceAgent      string                 `json:"source_agent"`
	TargetAgent      string                 `json:"target_agent"`
	TransfersControl bool                   `json:"transfers_control"`
	Responses        []*ResponseMessageType `json:"responses"`
}

type ResponseMessageType struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	MessageType json.RawMessage `json:"message_type"`
}

type ModelSelectionRule struct {
	Complexity optional.Optional[ModelComplexityType] `json:"complexity"`
	MatchTags  map[string]string                      `json:"match_tags"`
	// ProviderType is model.ProviderType.Key().
	ProviderType string `json:"provider_type"`
	// ProviderID names the provider whose secrets ProviderConfig leaves out.
	ProviderID     string          `json:"provider_id"`
	ProviderConfig json.RawMessage `json:"provider_config"`
	ProfileConfig  json.RawMessage `json:"profile_config"`
}

// RouteInfo is a route as a mesh picks a version from it. The mesh picks for
// each request, so the route can be cached like the rest of the configuration
// while traffic is still split by the weights.
type RouteInfo struct {
	RouteID  string             `json:"route_id"`
	MeshID   string             `json:"mesh_id"`
	Segments []RouteSegmentInfo `json:"segments"`
}

type RouteSegmentInfo struct {
	// MeshVersionID is unset for the draft of the route's mesh.
	MeshVersionID optional.Optional[string] `json:"mesh_version_id"`
	Weight        int                       `json:"weight"`
}

type APIKeyInfo struct {
	Scopes     []string `json:"scopes"`
	SecretHash string   `json:"secret_hash"`
}

type WebhookInfo struct {
	// DestinationID is the destination's ID, which its handler's secrets are
	// kept under. The destination is fetched by its external ID.
	DestinationID    string                    `json:"destination_id"`
	MeshID           string                    `json:"mesh_id"`
	MeshVersionLabel optional.Optional[string] `json:"mesh_version_label"`
	RouteID          optional.Optional[string] `json:"route_id"`
	InputName        string                    `json:"input_name"`
	HandlerType      string                    `json:"handler_type"`
	HandlerConfig    map[string]string         `json:"handler_config"`
	// HandlerArtifactID names the handler code, fetched from
	// /webhook_handler_artifacts/{id}/bytes. Empty when there is no handler.
	HandlerArtifactID     string `json:"handler_artifact_id"`
	HandlerArtifactSHA256 string `json:"handler_artifact_sha256"`
}

type ErrorInfo struct {
	Message string `json:"message"`
}

// The trace responses carry only the IDs the mesh passes back. Each ID is
// the cloud's encoded form, and the mesh never decodes it: the cloud encrypts
// IDs with its own key.

// TraceRequestInfo is the response to POST /trace/requests.
type TraceRequestInfo struct {
	ID string `json:"id"`
}

// TraceHopInfo is the response to POST /trace/hops and /trace/hops/root.
type TraceHopInfo struct {
	ID string `json:"id"`
}

// TraceHopCheckpointInfo is the response to GET /trace/hop_checkpoints.
type TraceHopCheckpointInfo struct {
	HopID string `json:"hop_id"`
}

// TraceMessageInfo is the response to POST /trace/messages.
type TraceMessageInfo struct {
	ID string `json:"id"`
}

// Request bodies for each POST endpoint.

// StartTraceRequest is the body for POST /trace/start.
type StartTraceRequest struct {
	ConversationID string `json:"conversation_id"`
	MeshVersionID  string `json:"mesh_version_id"`
}

// CreateTraceRequestRequest is the body for POST /trace/requests.
type CreateTraceRequestRequest struct {
	ConversationID        string `json:"conversation_id"`
	ConversationRequestID string `json:"conversation_request_id"`
}

// SetTraceRequestStatusRequest is the body for POST /trace/requests/status.
// StatusData is the final output of a cancelled or failed request, as JSON.
type SetTraceRequestStatusRequest struct {
	ConversationRequestID string          `json:"conversation_request_id"`
	Status                string          `json:"status"`
	StatusData            json.RawMessage `json:"status_data,omitempty"`
}

// CreateRootHopRequest is the body for POST /trace/hops/root.
type CreateRootHopRequest struct {
	TraceRequestID string `json:"trace_request_id"`
	LinkID         string `json:"link_id"`
	ActionID       string `json:"action_id"`
}

// CreateTraceHopRequest is the body for POST /trace/hops.
type CreateTraceHopRequest struct {
	ParentHopID           string `json:"parent_hop_id"`
	ConversationRequestID string `json:"conversation_request_id"`
	LinkID                string `json:"link_id"`
	ActionID              string `json:"action_id"`
}

// CreateTraceHopCheckpointRequest is the body for POST /trace/hop_checkpoints.
type CreateTraceHopCheckpointRequest struct {
	HopID        string `json:"hop_id"`
	CheckpointID string `json:"checkpoint_id"`
}

// CreateTraceMessageRequest is the body for POST /trace/messages.
type CreateTraceMessageRequest struct {
	HopID        string                    `json:"hop_id"`
	MessageRole  string                    `json:"message_role"`
	MessageParts json.RawMessage           `json:"message_parts"`
	IsError      bool                      `json:"is_error"`
	ErrorMessage optional.Optional[string] `json:"error_message"`
}

// CreateModelTraceRequest is the body for POST /trace/models.
type CreateModelTraceRequest struct {
	TraceMessageID   string                    `json:"trace_message_id"`
	ProviderType     string                    `json:"provider_type"`
	TimeStart        time.Time                 `json:"time_start"`
	TimeEnd          time.Time                 `json:"time_end"`
	TokensIn         optional.Optional[int]    `json:"tokens_in"`
	TokensOut        optional.Optional[int]    `json:"tokens_out"`
	ModelName        optional.Optional[string] `json:"model_name"`
	Config           json.RawMessage           `json:"config,omitempty"`
	Usage            json.RawMessage           `json:"usage,omitempty"`
	TokensTotal      *int                      `json:"tokens_total,omitempty"`
	TokensUncachedIn *int                      `json:"tokens_uncached_in,omitempty"`
	TokensCacheRead  *int                      `json:"tokens_cache_read,omitempty"`
	TokensCacheWrite *int                      `json:"tokens_cache_write,omitempty"`
	TokensReasoning  *int                      `json:"tokens_reasoning,omitempty"`
	CostTotal        *float64                  `json:"cost_total,omitempty"`
	Metadata         json.RawMessage           `json:"metadata,omitempty"`
	CostBreakdown    json.RawMessage           `json:"cost_breakdown,omitempty"`
}

// MemoryStoreInfo is one memory store of a mesh, as the cloud returns it. The
// records of that memory stay on the mesh; this is the configuration of it.
type MemoryStoreInfo struct {
	MemoryStoreID             string `json:"memory_store_id"`
	Name                      string `json:"name"`
	IngestConversations       bool   `json:"ingest_conversations"`
	IndexConversationMessages bool   `json:"index_conversation_messages"`
	EmbeddingProfileID        string `json:"embedding_profile_id,omitempty"`
	UserNameTagKey            string `json:"user_name_tag_key,omitempty"`

	// ExtractIntervalSeconds and ConsolidateIntervalSeconds are how often the
	// mesh plans each layer of this store, in seconds. A value of zero or less
	// takes the default of that layer, so a cloud that sets neither leaves
	// the mesh at its defaults.
	ExtractIntervalSeconds     int `json:"extract_interval_seconds"`
	ConsolidateIntervalSeconds int `json:"consolidate_interval_seconds"`

	Scopes []*MemoryScopeInfo `json:"scopes"`
}

// MemoryScopeInfo is one scope of a memory store.
type MemoryScopeInfo struct {
	// MemoryStoreScopeID and MemoryStoreID name the scope and the store it
	// belongs to. Both are set whether the scope is read on its own or with its
	// store.
	MemoryStoreScopeID string `json:"memory_store_scope_id"`
	MemoryStoreID      string `json:"memory_store_id,omitempty"`

	Description string `json:"description,omitempty"`

	// Kind is "sliced" or "unsliced".
	Kind string `json:"kind"`

	// Key is the tag key every record of this scope takes, and it names the
	// scope. Value is what an unsliced scope applies with it. Match is the tag
	// key that selects the documents of the scope.
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
	Match string `json:"match,omitempty"`

	ExtractionEnabled        bool   `json:"extraction_enabled"`
	ExtractionPrompt         string `json:"extraction_prompt,omitempty"`
	ExtractionModelProfileID string `json:"extraction_model_profile_id,omitempty"`

	ConsolidationEnabled        bool   `json:"consolidation_enabled"`
	ConsolidationPrompt         string `json:"consolidation_prompt,omitempty"`
	ConsolidationModelProfileID string `json:"consolidation_model_profile_id,omitempty"`
}

// MemoryStoresInfo is every memory store in the cloud, or the ones one mesh
// has attached.
type MemoryStoresInfo struct {
	Stores []*MemoryStoreInfo `json:"stores"`
}

// MeshInfo is what a mesh is called. The agent of a conversation speaks under
// that name.
type MeshInfo struct {
	MeshID string `json:"mesh_id"`
	Name   string `json:"name"`

	// MemoryStore is the memory this mesh holds, and it is absent for a mesh
	// with none.
	MemoryStore *MemoryStoreInfo `json:"memory_store,omitempty"`
}

// ModelProfileInfo is one model profile with the provider that serves it, which
// is what building a model needs.
type ModelProfileInfo struct {
	ModelProfileID string          `json:"model_profile_id"`
	Name           string          `json:"name"`
	ProviderType   string          `json:"provider_type"`
	ProviderID     string          `json:"provider_id"`
	ProviderConfig json.RawMessage `json:"provider_config"`
	ProfileConfig  json.RawMessage `json:"profile_config"`
}

// EmbeddingProfileInfo is one embedding profile with the provider that serves
// it.
type EmbeddingProfileInfo struct {
	EmbeddingProfileID string          `json:"embedding_profile_id"`
	Name               string          `json:"name"`
	ProviderType       string          `json:"provider_type"`
	ProviderID         string          `json:"provider_id"`
	ProviderConfig     json.RawMessage `json:"provider_config"`
	ProfileConfig      json.RawMessage `json:"profile_config"`
	Dimensions         int             `json:"dimensions"`
}

// CredentialDescription is a stored credential without its secrets.
type CredentialDescription struct {
	OwnerKind string            `json:"owner_kind"`
	OwnerID   string            `json:"owner_id"`
	Name      string            `json:"name"`
	Method    string            `json:"method"`
	Metadata  json.RawMessage   `json:"metadata"`
	OAuth     *credential.OAuth `json:"oauth,omitempty"`
	Roles     []string          `json:"roles"`
}

// CredentialSecret is one secret of a credential.
type CredentialSecret struct {
	Value []byte `json:"value"`
}

// CredentialAccessToken is a credential's current access token.
type CredentialAccessToken struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type,omitempty"`
	Expiry      time.Time `json:"expiry,omitzero"`
}

// CredentialRejection reports that a server refused an access token.
type CredentialRejection struct {
	AccessToken string `json:"access_token"`
}

// AccessPoint is an access point as a runtime node needs it at request time.
type AccessPoint struct {
	ID                     string              `json:"id"`
	Tags                   []*common.Tag       `json:"tags"`
	AuthorizationServerURL string              `json:"authorization_server_url,omitempty"`
	IssuesTokens           bool                `json:"issues_tokens"`
	Issuers                []AccessPointIssuer `json:"issuers"`
}

// AccessPointIssuer is an issuer whose tokens an access point accepts.
type AccessPointIssuer struct {
	Issuer   string          `json:"issuer"`
	Audience string          `json:"audience,omitempty"`
	JwksURL  string          `json:"jwks_url,omitempty"`
	JWKS     json.RawMessage `json:"jwks,omitempty"`
}

// AccessPointClientPresentation is a client ID and secret a caller presented,
// for the configuration server to check.
type AccessPointClientPresentation struct {
	ClientID string `json:"client_id"`
	Secret   string `json:"secret"`
}

// AccessPointClient is what a presented client ID and secret, or for the
// authorization endpoint a client ID alone, resolved to.
type AccessPointClient struct {
	ClientID             string         `json:"client_id"`
	Claims               map[string]any `json:"claims"`
	TokenLifetimeSeconds int            `json:"token_lifetime_seconds"`
	RedirectURIs         []string       `json:"redirect_uris"`
}

// BoundaryTarget is a boundary target resolved on the configuration server:
// the mesh version and route as rules see them, the current tags of the
// access point the caller came through, and the boundaries that apply. The
// node compiles the documents.
type BoundaryTarget struct {
	Mesh            boundary.Mesh        `json:"mesh"`
	Route           *boundary.Route      `json:"route,omitempty"`
	AccessPointTags []*common.Tag        `json:"access_point_tags,omitempty"`
	Boundaries      []BoundaryDefinition `json:"boundaries"`
}

// BoundaryDefinition is a boundary as it is stored. UpdatedAt changes each
// time it is saved, so a node compiles it again only then.
type BoundaryDefinition struct {
	ID         string               `json:"id"`
	UpdatedAt  time.Time            `json:"updated_at"`
	Definition *boundary.Definition `json:"definition"`
}
