// Generated source. DO NOT EDIT
package configuration

import ()

type TaskDefinitionUIFormCreateParams struct {
	TaskDefinitionID TaskDefinitionID `modelg:"immutable"`
	Type             string           `modelg:"immutable"`
	Definition       string           `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"task_definition_ui_form",
		"Task Definition UI Form",
		"Task Definition UI Forms",

		"created_at", "Created At",

		"definition", "Definition",

		"id", "Id",

		"task_definition_id", "Task Definition Id",

		"type", "Type",

		"updated_at", "Updated At",
	)
}
