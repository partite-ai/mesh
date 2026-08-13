// Generated source. DO NOT EDIT
package configuration

import ()

type TaskAgentAssociationCreateParams struct {
	AgentVersionID   AgentVersionID   `modelg:"immutable"`
	TaskDefinitionID TaskDefinitionID `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"task_agent_association",
		"Agent",
		"Agents",

		"agent_version_id", "Agent Version Id",

		"created_at", "Created At",

		"id", "Id",

		"task_definition_id", "Task Definition Id",

		"updated_at", "Updated At",
	)
}
