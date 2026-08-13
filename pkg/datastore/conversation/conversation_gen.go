// Generated source. DO NOT EDIT
package conversation

import ()

type ConversationCreateParams struct {
	MeshID        string `modelg:"immutable"`
	MeshVersionID string `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"conversation",
		"Conversation",
		"",

		"created_at", "Created At",

		"id", "Id",

		"mesh_id", "Mesh Id",

		"mesh_version_id", "Mesh Version Id",

		"updated_at", "Updated At",
	)
}
