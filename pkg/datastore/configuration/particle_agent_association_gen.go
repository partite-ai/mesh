// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type ParticleAgentAssociationCreateParams struct {
	AgentVersionID      AgentVersionID                   `modelg:"immutable"`
	InstalledParticleID InstalledParticleID              `modelg:"immutable"`
	ToolFilter          *InstalledParticleToolFilterSpec `modelg:"converter:json"`
	KVScope             ParticleKVScope                  `db:"kv_scope"`
}

type ParticleAgentAssociationUpdateParams struct {
	ToolFilter optional.Optional[*InstalledParticleToolFilterSpec] `modelg:"converter:json"`
	KVScope    optional.Optional[ParticleKVScope]                  `db:"kv_scope"`
}

func init() {
	registerModelTableInfo(
		"particle_agent_association",
		"Agent",
		"Agents",

		"agent_version_id", "Agent Version Id",

		"created_at", "Created At",

		"id", "Id",

		"installed_particle_id", "Installed Particle Id",

		"kv_scope", "Kv Scope",

		"tool_filter", "Tool Filter",

		"updated_at", "Updated At",
	)
}
