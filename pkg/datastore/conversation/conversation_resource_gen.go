// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
	"time"
)

type ConversationResourceCreateParams struct {
	ConversationID ConversationID               `modelg:"immutable"`
	Handle         string                       `modelg:"immutable"`
	Kind           string                       `modelg:"immutable"`
	Source         string                       `modelg:"immutable"`
	URI            string                       `modelg:"immutable"`
	Name           string                       `modelg:"immutable"`
	Description    string                       `modelg:"immutable"`
	MimeType       string                       `modelg:"immutable"`
	Meta           serializable.VMap            `modelg:"immutable"`
	AssetID        optional.Optional[AssetID]   `modelg:"immutable"`
	Size           optional.Optional[int64]     `modelg:"immutable"`
	LastModified   optional.Optional[time.Time] `modelg:"immutable"`
	UserOnly       bool                         `modelg:"immutable"`
	ReadOfHandle   optional.Optional[string]    `modelg:"immutable"`
	ReadOffset     optional.Optional[int]       `modelg:"immutable"`
	ReadLimit      optional.Optional[int]       `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"conversation_resource",
		"Conversation Resource",
		"",

		"asset_id", "Asset Id",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"description", "Description",

		"handle", "Handle",

		"id", "Id",

		"kind", "Kind",

		"last_modified", "Last Modified",

		"meta", "Meta",

		"mime_type", "Mime Type",

		"name", "Name",

		"read_limit", "Read Limit",

		"read_of_handle", "Read Of Handle",

		"read_offset", "Read Offset",

		"size", "Size",

		"source", "Source",

		"uri", "Uri",

		"user_only", "User Only",
	)
}
