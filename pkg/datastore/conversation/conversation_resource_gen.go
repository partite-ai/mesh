// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConversationResourceCreateParams struct {
	ConversationID ConversationID    `modelg:"immutable"`
	Handle         string            `modelg:"immutable"`
	Source         string            `modelg:"immutable"`
	URI            string            `modelg:"immutable"`
	Name           string            `modelg:"immutable"`
	Description    string            `modelg:"immutable"`
	MimeType       string            `modelg:"immutable"`
	Meta           serializable.VMap `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"conversation_resource",
		"Conversation Resource",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"description", "Description",

		"handle", "Handle",

		"id", "Id",

		"meta", "Meta",

		"mime_type", "Mime Type",

		"name", "Name",

		"source", "Source",

		"uri", "Uri",
	)
}
