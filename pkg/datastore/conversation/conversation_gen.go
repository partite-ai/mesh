// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type ConversationCreateParams struct {
	MeshID        string                    `modelg:"immutable"`
	MeshVersionID string                    `modelg:"immutable"`
	ExternalID    optional.Optional[string] `modelg:"immutable"`
	Tags          []*common.Tag             `modelg:"immutable,converter:json"`
}

func init() {
	registerModelTableInfo(
		"conversation",
		"Conversation",
		"",

		"created_at", "Created At",

		"external_id", "External Id",

		"id", "Id",

		"mesh_id", "Mesh Id",

		"mesh_version_id", "Mesh Version Id",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
