// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type TaskDefinitionCreateParams struct {
	Name              string
	Description       string
	InputMessageType  *serializable.TMap
	OutputMessageType *serializable.TMap
}

type TaskDefinitionUpdateParams struct {
	Name              optional.Optional[string]
	Description       optional.Optional[string]
	InputMessageType  optional.Optional[*serializable.TMap]
	OutputMessageType optional.Optional[*serializable.TMap]
}

func init() {
	registerModelTableInfo(
		"task_definition",
		"Task Definition",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"input_message_type", "Input Message Type",

		"name", "Name",

		"output_message_type", "Output Message Type",

		"updated_at", "Updated At",
	)
}
