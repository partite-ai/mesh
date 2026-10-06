// Generated source. DO NOT EDIT
package configuration

import ()

type SkillFileCreateParams struct {
	SkillID SkillID `modelg:"immutable"`
	Path    string  `modelg:"immutable"`
	Content string  `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"skill_file",
		"Skill File",
		"",

		"content", "Content",

		"created_at", "Created At",

		"id", "Id",

		"path", "Path",

		"size", "Size",

		"skill_id", "Skill Id",

		"updated_at", "Updated At",
	)
}
