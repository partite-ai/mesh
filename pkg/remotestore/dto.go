package remotestore

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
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
	McpConnectionTransportTypeServerInitiatedHTTP McpConnectionTransportType = "server_initiated_http"
	McpConnectionTransportTypeStdio               McpConnectionTransportType = "stdio"
	McpConnectionTransportTypeHTTP                McpConnectionTransportType = "http"
)

type McpConnectionTransportServerInitiatedHTTP struct{}

type McpConnectionTransportStdio struct {
	Command     string   `json:"command"`
	Arguments   []string `json:"arguments"`
	Environment []string `json:"environment"`
}

type McpConnectionTransportHTTP struct {
	URL                    string                          `json:"url"`
	AuthenticationType     McpConnectionAuthenticationType `json:"authentication_type"`
	AuthenticationSettings json.RawMessage                 `json:"authentication_settings,omitempty"`
}

type McpConnectionAuthenticationType string

const (
	McpConnectionAuthenticationTypeOAuthClientCredentials McpConnectionAuthenticationType = "oauth_client_credentials"
	McpConnectionAuthenticationTypeOAuthAuthorizationCode McpConnectionAuthenticationType = "oauth_authorization_code"
	McpConnectionAuthenticationTypeBasic                  McpConnectionAuthenticationType = "basic"
	McpConnectionAuthenticationTypeHeaders                McpConnectionAuthenticationType = "headers"
)

type McpConnectionAuthenticationSettingsBasic struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

type McpConnectionAuthenticationSettingsHeaders struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type McpOAuthClientInfo struct {
	ClientID     string                       `json:"client_id"`
	ClientSecret string                       `json:"client_secret"`
	TokenURL     string                       `json:"token_url"`
	Scopes       []string                     `json:"scopes"`
	Expiry       optional.Optional[time.Time] `json:"expiry"`
}

type McpOAuthToken struct {
	AccessToken       string                       `json:"access_token"`
	RefreshToken      string                       `json:"refresh_token"`
	AccessTokenExpiry optional.Optional[time.Time] `json:"access_token_expiry"`
}

type MeshVersionInfo struct {
	MeshID              string                `json:"mesh_id"`
	MeshVersionID       string                `json:"mesh_version_id"`
	Agents              []*AgentVersionInfo   `json:"agents"`
	Inputs              []*InputInfo          `json:"inputs"`
	Links               []*LinkInfo           `json:"links"`
	ModelSelectionRules []*ModelSelectionRule `json:"model_selection_rules"`
}

type AgentVersionInfo struct {
	AgentVersionID              string                          `json:"agent_version_id"`
	Identity                    string                          `json:"identity"`
	TaskInstructions            string                          `json:"task_instructions"`
	MemorySlots                 []*MemorySlotInfo               `json:"memory_slots"`
	Tags                        map[string]string               `json:"tags"`
	ModelComplexity             ModelComplexityType             `json:"model_complexity"`
	InputMessageType            json.RawMessage                 `json:"input_message_type"`
	McpConnections              []*McpConnectionAssociationInfo `json:"mcp_connections"`
	Particles                   []*ParticleAgentAssociationInfo `json:"particles"`
	Tasks                       []*TaskDefinitionInfo           `json:"tasks"`
	SendThinkingToUser          optional.Optional[bool]         `json:"send_thinking_to_user"`
	SendMessagesToUser          optional.Optional[bool]         `json:"send_messages_to_user"`
	AskQuestionsToUser          optional.Optional[bool]         `json:"ask_questions_to_user"`
	PreserveConversationHistory optional.Optional[bool]         `json:"preserve_conversation_history"`
}

type TaskDefinitionInfo struct {
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	InputMessageType  json.RawMessage `json:"input_message_type"`
	OutputMessageType json.RawMessage `json:"output_message_type"`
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
	McpConnectionID string                                    `json:"mcp_connection_id"`
	FilterType      configuration.McpConnectionToolFilterType `json:"tool_filter_type"`
	ToolNames       []string                                  `json:"tool_names,omitempty"`
	ToolNamePattern string                                    `json:"tool_name_pattern,omitempty"`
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

// ParticleCredentialInfo carries one credential entry for an installed
// particle. A single install can have multiple named credentials (e.g.
// "github", "openai"), each configured to one method (e.g. "pat",
// "oauth"). Name is the credential name from the particle manifest;
// Method is the user-selected method within that credential.
//
// ID is the stable, store-generated synthetic identifier that
// credentials.Descriptor.ID maps to. Callers that captured it from a
// prior fetch can re-resolve the row even if the name changes.
//
// Secrets travels as a map of upstream credentials.SecretRole -> bytes.
// Mirrors MCP's mixed cleartext-secret approach
// (McpConnectionAuthenticationSettingsBasic.Password).
type ParticleCredentialInfo struct {
	ID                  string            `json:"id"`
	InstalledParticleID string            `json:"installed_particle_id"`
	Name                string            `json:"name"`
	Method              string            `json:"method"`
	MetadataJSON        json.RawMessage   `json:"metadata_json"`
	Secrets             map[string][]byte `json:"secrets"`
}

// ParticleCredentialSummary is the list-endpoint shape: lightweight
// metadata-only entries with no secrets, mirroring credentials.ListEntry.
type ParticleCredentialSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Kind   string `json:"kind"`
}

// ParticleOAuthClientInfo mirrors McpOAuthClientInfo for particle-side OAuth.
type ParticleOAuthClientInfo struct {
	ClientID     string                       `json:"client_id"`
	ClientSecret string                       `json:"client_secret"`
	TokenURL     string                       `json:"token_url"`
	Scopes       []string                     `json:"scopes"`
	Expiry       optional.Optional[time.Time] `json:"expiry"`
}

// ParticleOAuthToken mirrors McpOAuthToken for particle-side OAuth tokens
// that are stored server-side and refreshed via POST.
type ParticleOAuthToken struct {
	AccessToken       string                       `json:"access_token"`
	RefreshToken      string                       `json:"refresh_token"`
	AccessTokenExpiry optional.Optional[time.Time] `json:"access_token_expiry"`
}

// ParticleAgentAssociationInfo is the embed in AgentVersionInfo describing
// which installed particles an agent version uses, with tool-level
// selection.
type ParticleAgentAssociationInfo struct {
	InstalledParticleID string                                        `json:"installed_particle_id"`
	FilterType          configuration.InstalledParticleToolFilterType `json:"tool_filter_type"`
	ToolNames           []string                                      `json:"tool_names,omitempty"`
	ToolNamePattern     string                                        `json:"tool_name_pattern,omitempty"`
}

// InstalledParticleMountInfo is one mount entry in the cloud DTO.
type InstalledParticleMountInfo struct {
	MountName   string `json:"mount_name"`
	WorkspaceID string `json:"workspace_id"`
}

// InstalledParticleMountsInfo is the cloud response to GET
// /installed_particles/{id}/mounts. It carries the resolved kv +
// mount workspace wiring the executor needs to dispatch any tool
// call on this install. KVWorkspaceID is empty when the install has
// no kv binding — a normal state for particles whose manifest doesn't
// grant the KV capability; omitempty keeps the empty case off the
// wire.
type InstalledParticleMountsInfo struct {
	KvWorkspaceID string                       `json:"kv_workspace_id,omitempty"`
	Mounts        []InstalledParticleMountInfo `json:"mounts,omitempty"`
}

// WorkspaceInfo is the cloud response shape for the workspace CRUD
// endpoints. Scope is the integer-encoded configuration.WorkspaceScope.
type WorkspaceInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Scope int    `json:"scope"`
}

type MemorySlotInfo struct {
	Name        string          `json:"name"`
	Scope       MemoryScopeType `json:"scope"`
	Description string          `json:"description"`
	MessageType json.RawMessage `json:"message_type"`
	CanRead     string          `json:"agent_can_read"`
	CanWrite    string          `json:"agent_can_write"`
}

type MemoryScopeType string

const (
	MemoryScopeTypeGlobal  MemoryScopeType = "global"
	MemoryScopeTypeLocal   MemoryScopeType = "local"
	MemoryScopeTypeRequest MemoryScopeType = "request"
)

func FromMemoryScope(scope memory.Scope) MemoryScopeType {
	switch scope {
	case memory.ScopeGlobal:
		return MemoryScopeTypeGlobal
	case memory.ScopeLocal:
		return MemoryScopeTypeLocal
	case memory.ScopeRequest:
		return MemoryScopeTypeRequest
	default:
		return "" // Invalid scope, return empty string
	}
}

func (s MemoryScopeType) ToMemoryScope() memory.Scope {
	switch s {
	case MemoryScopeTypeGlobal:
		return memory.ScopeGlobal
	case MemoryScopeTypeLocal:
		return memory.ScopeLocal
	case MemoryScopeTypeRequest:
		return memory.ScopeRequest
	default:
		return 0 // Invalid scope type, return zero value
	}
}

func (s *MemoryScopeType) UnmarshalJSON(data []byte) error {
	var scope string
	if err := json.Unmarshal(data, &scope); err != nil {
		return err
	}

	switch scope {
	case "global":
		*s = MemoryScopeTypeGlobal
	case "local":
		*s = MemoryScopeTypeLocal
	case "request":
		*s = MemoryScopeTypeRequest
	default:
		return fmt.Errorf("invalid memory scope type: %s", scope)
	}
	return nil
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
	Complexity     optional.Optional[ModelComplexityType] `json:"complexity"`
	MatchTags      map[string]string                      `json:"match_tags"`
	ProviderType   ModelProviderType                      `json:"provider_type"`
	ProviderConfig json.RawMessage                        `json:"provider_config"`
	ProfileConfig  json.RawMessage                        `json:"profile_config"`
}

type ModelProviderType string

const (
	ModelProviderTypeAnthropic        ModelProviderType = "anthropic"
	ModelProviderTypeOpenAI           ModelProviderType = "openai"
	ModelProviderTypeGoogleGenAI      ModelProviderType = "googlegenai"
	ModelProviderTypeOpenAICompatible ModelProviderType = "openai_compatible"
)

// FromModelProviderType maps configuration's int-keyed enum to the wire's
// string-keyed enum. Returns the empty string for unknown values; callers
// that need to reject invalid inputs should check explicitly.
func FromModelProviderType(t configuration.ModelProviderType) ModelProviderType {
	switch t {
	case configuration.ModelProviderTypeAnthropic:
		return ModelProviderTypeAnthropic
	case configuration.ModelProviderTypeOpenAI:
		return ModelProviderTypeOpenAI
	case configuration.ModelProviderTypeGoogleGenAI:
		return ModelProviderTypeGoogleGenAI
	case configuration.ModelProviderTypeOpenAICompatible:
		return ModelProviderTypeOpenAICompatible
	}
	return ""
}

// ToModelProviderType maps a wire-string enum to configuration's int-keyed
// enum. Returns zero for unknown values.
func (t ModelProviderType) ToModelProviderType() configuration.ModelProviderType {
	switch t {
	case ModelProviderTypeAnthropic:
		return configuration.ModelProviderTypeAnthropic
	case ModelProviderTypeOpenAI:
		return configuration.ModelProviderTypeOpenAI
	case ModelProviderTypeGoogleGenAI:
		return configuration.ModelProviderTypeGoogleGenAI
	case ModelProviderTypeOpenAICompatible:
		return configuration.ModelProviderTypeOpenAICompatible
	}
	return 0
}

type APIKeyInfo struct {
	Scopes     []string `json:"scopes"`
	SecretHash string   `json:"secret_hash"`
}

type WebhookInfo struct {
	MeshID           string                    `json:"mesh_id"`
	MeshVersionLabel optional.Optional[string] `json:"mesh_version_label"`
	RouteID          optional.Optional[string] `json:"route_id"`
	InputName        string                    `json:"input_name"`
	HandlerType      string                    `json:"handler_type"`
	HandlerConfig    map[string]string         `json:"handler_config"`
	HandlerCode      []byte                    `json:"handler_code"`
}

type ErrorInfo struct {
	Message string `json:"message"`
}

// TraceInfo is the wire shape of trace.Trace.
type TraceInfo struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	SnapshotID     string    `json:"snapshot_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// TraceRequestInfo is the wire shape of trace.TraceRequest.
type TraceRequestInfo struct {
	ID                    string    `json:"id"`
	TraceID               string    `json:"trace_id"`
	ConversationRequestID string    `json:"conversation_request_id"`
	CreatedAt             time.Time `json:"created_at"`
}

// TraceHopInfo is the wire shape of trace.TraceHop. ParentID is empty for
// the root hop of a request.
type TraceHopInfo struct {
	ID             string    `json:"id"`
	ParentID       string    `json:"parent_id,omitempty"`
	TraceRequestID string    `json:"trace_request_id"`
	LinkID         string    `json:"link_id"`
	ActionID       string    `json:"action_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// TraceHopCheckpointInfo is the wire shape of trace.TraceHopCheckpoint.
type TraceHopCheckpointInfo struct {
	HopID        string    `json:"hop_id"`
	CheckpointID string    `json:"checkpoint_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// TraceMessageInfo is the wire shape of trace.TraceMessage. MessageParts is
// the serializable.Value re-encoded as JSON; the cloud reads it back to a
// serializable.Value before storing.
type TraceMessageInfo struct {
	ID           string                    `json:"id"`
	HopID        string                    `json:"hop_id"`
	MessageRole  string                    `json:"message_role"`
	MessageParts json.RawMessage           `json:"message_parts"`
	IsError      bool                      `json:"is_error"`
	ErrorMessage optional.Optional[string] `json:"error_message"`
	CreatedAt    time.Time                 `json:"created_at"`
}

// TraceModelInfo is the wire shape of trace.TraceModel.
type TraceModelInfo struct {
	ID             string                    `json:"id"`
	TraceMessageID string                    `json:"trace_message_id"`
	ProviderType   ModelProviderType         `json:"provider_type"`
	TimeStart      time.Time                 `json:"time_start"`
	TimeEnd        time.Time                 `json:"time_end"`
	TokensIn       optional.Optional[int]    `json:"tokens_in"`
	TokensOut      optional.Optional[int]    `json:"tokens_out"`
	ModelName      optional.Optional[string] `json:"model_name"`
	Config         json.RawMessage           `json:"config,omitempty"`
	Usage          json.RawMessage           `json:"usage,omitempty"`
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
	TraceMessageID string                    `json:"trace_message_id"`
	ProviderType   ModelProviderType         `json:"provider_type"`
	TimeStart      time.Time                 `json:"time_start"`
	TimeEnd        time.Time                 `json:"time_end"`
	TokensIn       optional.Optional[int]    `json:"tokens_in"`
	TokensOut      optional.Optional[int]    `json:"tokens_out"`
	ModelName      optional.Optional[string] `json:"model_name"`
	Config         json.RawMessage           `json:"config,omitempty"`
	Usage          json.RawMessage           `json:"usage,omitempty"`
}
