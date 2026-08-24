// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type WorkspaceCreateParams struct {
	Name  string
	Scope WorkspaceScope `modelg:"immutable"`
}

type WorkspaceUpdateParams struct {
	Name optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"workspace",
		"Workspace",
		"",

		"created_at", "Created At",

		"id", "Id",

		"name", "Name",

		"scope", "Scope",

		"updated_at", "Updated At",
	)
}
