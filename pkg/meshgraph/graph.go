// Package meshgraph builds a mesh from the graph of a mesh version: its agent
// versions with what each is given, its inputs, its links and its model set
// rules. Where the graph is read from is up to the caller.
package meshgraph

import (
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

// A Graph is a mesh version as a mesh is built from it. IDs are in their
// external form.
type Graph struct {
	MeshID string
	// AgentVersions are the agent versions the inputs and links name, by ID.
	AgentVersions map[string]*AgentVersion
	Inputs        []*Input
	Links         []*Link
	ModelSetRules []provider.Rule
}

type AgentVersion struct {
	ID                 string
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
	ID         string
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
	ID             string
	Name           string
	AgentVersionID string
	Responses      []*mesh.ResponseDescription
}

// A Link lets one agent version hand work to another. A link that does not
// transfer control has at least one response.
type Link struct {
	ID                 string
	Name               string
	Description        string
	FromAgentVersionID string
	ToAgentVersionID   string
	TransfersControl   bool
	Responses          []*mesh.ResponseDescription
}
