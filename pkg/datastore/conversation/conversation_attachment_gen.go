// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type ConversationAttachmentUpdateParams struct {
	Data optional.Optional[serializable.Value]
}

func init() {
	registerModelTableInfo(
		"conversation_attachment",
		"Conversation Attachment",
		"",

		"attachment_id", "Attachment Id",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"data", "Data",

		"id", "Id",

		"request_id", "Request Id",

		"updated_at", "Updated At",
	)
}
