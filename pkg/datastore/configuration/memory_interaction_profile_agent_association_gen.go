// Generated source. DO NOT EDIT
package configuration

import ()

type MemoryInteractionProfileAgentAssociationCreateParams struct {
	AgentVersionID             AgentVersionID             `modelg:"immutable"`
	MemoryInteractionProfileID MemoryInteractionProfileID `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"memory_interaction_profile_agent_association",
		"Agent",
		"Agents",

		"agent_version_id", "Agent Version Id",

		"created_at", "Created At",

		"id", "Id",

		"memory_interaction_profile_id", "Memory Interaction Profile Id",

		"updated_at", "Updated At",
	)
}
