// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type ConversationRequestCreateParams struct {
	ConversationID ConversationID `modelg:"immutable"`
	Request        serializable.Value
	Status         ConversationRequestStatus
}

type ConversationRequestUpdateParams struct {
	Request optional.Optional[serializable.Value]
	Status  optional.Optional[ConversationRequestStatus]
}

func init() {
	registerModelTableInfo(
		"conversation_request",
		"Conversation Request",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"id", "Id",

		"request", "Request",

		"status", "Status",

		"updated_at", "Updated At",
	)
}
