// Generated source. DO NOT EDIT
package configuration

import ()

type SkillAgentAssociationCreateParams struct {
	AgentVersionID AgentVersionID `modelg:"immutable"`
	SkillID        SkillID        `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"skill_agent_association",
		"Agent",
		"Agents",

		"agent_version_id", "Agent Version Id",

		"created_at", "Created At",

		"id", "Id",

		"skill_id", "Skill Id",

		"updated_at", "Updated At",
	)
}
