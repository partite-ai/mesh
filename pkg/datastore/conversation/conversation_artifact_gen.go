// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConversationArtifactCreateParams struct {
	ConversationID     ConversationID                   `modelg:"immutable"`
	URL                string                           `modelg:"immutable"`
	MimeType           string                           `modelg:"immutable"`
	PromptInstructions string                           `modelg:"immutable"`
	Metadata           serializable.VMap                `modelg:"immutable"`
	Operations         []*ConversationArtifactOperation `modelg:"immutable,converter:json"`
}

func init() {
	registerModelTableInfo(
		"conversation_artifact",
		"Conversation Artifact",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"handle_id", "Handle Id",

		"id", "Id",

		"metadata", "Metadata",

		"mime_type", "Mime Type",

		"operations", "Operations",

		"prompt_instructions", "Prompt Instructions",

		"updated_at", "Updated At",

		"url", "Url",
	)
}
