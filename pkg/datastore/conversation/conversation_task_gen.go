// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
	"time"
)

type ConversationTaskCreateParams struct {
	ID             ConversationTaskID
	ConversationID ConversationID
	ToolID         string
	Input          serializable.VMap
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ConversationTaskUpdateParams struct {
	ID             optional.Optional[ConversationTaskID]
	ConversationID optional.Optional[ConversationID]
	ToolID         optional.Optional[string]
	Input          optional.Optional[serializable.VMap]
	CreatedAt      optional.Optional[time.Time]
	UpdatedAt      optional.Optional[time.Time]
}

func init() {
	registerModelTableInfo(
		"conversation_task",
		"Conversation Task",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"id", "Id",

		"input", "Input",

		"tool_id", "Tool Id",

		"updated_at", "Updated At",
	)
}
