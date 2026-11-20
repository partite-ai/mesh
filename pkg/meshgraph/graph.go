// Package meshgraph builds a mesh from the graph of a mesh version: its agent
// versions with what each is given, its inputs, its links and its model set
// rules. It also builds what a trace records of the mesh version from the
// graph. Where the graph is read from is up to the caller.
package meshgraph

import (
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Graph is a mesh version as a mesh is built from it, and as a trace
// records it. IDs are in their external form.
type Graph struct {
	MeshID          mesh.ID
	MeshName        string
	MeshDescription optional.Optional[string]
	VersionID       mesh.VersionID
	VersionOrdinal  int
	ModelSetID      configuration.EncodedModelSetID
	// AgentVersions are the agent versions the inputs and links name, by ID.
	AgentVersions map[configuration.EncodedAgentVersionID]*AgentVersion
	Inputs        []*Input
	Links         []*Link
	ModelSetRules []provider.Rule
}

type AgentVersion struct {
	ID                 configuration.EncodedAgentVersionID
	AgentID            configuration.EncodedAgentID
	AgentName          string
	AgentDescription   optional.Optional[string]
	Ordinal            int
	Label              optional.Optional[string]
	InputMessageType   *serializable.TMap
	Identity           string
	TaskInstructions   string
	Tags               map[string]string
	ModelComplexity    model.Complexity
	SendThinkingToUser bool
	SendMessagesToUser bool
	McpConnections     []*McpConnection
	Particles          []*Particle
	MemoryProfiles     []*memory.InteractionProfile
	Tasks              []task.TaskDefinition
	Skills             []skill.Skill
}

// An McpConnection is a connection an agent version calls tools on. A nil
// ToolFilter gives the agent every tool the connection has.
type McpConnection struct {
	ID         configuration.EncodedMcpConnectionID
	Name       string
	ToolFilter *configuration.McpConnectionToolFilterSpec
}

// A Particle is an installed particle an agent version calls tools on. A nil
// ToolFilter gives the agent every tool the particle has.
type Particle struct {
	InstalledParticleID particle.ID
	Name                string
	ToolFilter          *configuration.InstalledParticleToolFilterSpec
}

// An Input is where a request enters the mesh, at one agent version. It has
// at least one response.
type Input struct {
	ID             configuration.EncodedInputID
	Name           string
	AgentVersionID configuration.EncodedAgentVersionID
	Responses      []*Response[configuration.InputResponse]
}

// A Link lets one agent version hand work to another. A link that does not
// transfer control has at least one response. A link that transfers control
// is built without its responses.
type Link struct {
	ID                 configuration.EncodedLinkID
	Name               string
	Description        string
	FromAgentVersionID configuration.EncodedAgentVersionID
	ToAgentVersionID   configuration.EncodedAgentVersionID
	TransfersControl   bool
	Responses          []*Response[configuration.LinkResponse]
}

// A Response is what an agent can send back over an input or a link. T is
// configuration.InputResponse or configuration.LinkResponse.
type Response[T any] struct {
	ID          common.EncodedID[T]
	Name        string
	Description string
	MessageType *serializable.TMap
}
