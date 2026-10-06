// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type SkillCreateParams struct {
	Name         string
	DeclaredName string
	Description  string
	Instructions string
}

type SkillUpdateParams struct {
	Name         optional.Optional[string]
	DeclaredName optional.Optional[string]
	Description  optional.Optional[string]
	Instructions optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"skill",
		"Skill",
		"",

		"created_at", "Created At",

		"declared_name", "Declared Name",

		"description", "Description",

		"id", "Id",

		"instructions", "Instructions",

		"name", "Name",

		"updated_at", "Updated At",
	)
}
