// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type AgentCreateParams struct {
	Name        string
	Description optional.Optional[string]
}

type AgentUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"agent",
		"Agent",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"updated_at", "Updated At",
	)
}
