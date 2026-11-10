// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type ConversationCreateParams struct {
	MeshID                string                                   `modelg:"immutable"`
	MeshVersionID         string                                   `modelg:"immutable"`
	ExternalID            optional.Optional[string]                `modelg:"immutable"`
	Tags                  []*common.Tag                            `modelg:"immutable,converter:json"`
	NotificationChannelID optional.Optional[NotificationChannelID] `modelg:"immutable"`
	TracingEnabled        bool                                     `modelg:"immutable"`
	OwnerAccessPointID    optional.Optional[string]                `modelg:"immutable"`
	OwnerIssuer           optional.Optional[string]                `modelg:"immutable"`
	OwnerSubject          optional.Optional[string]                `modelg:"immutable"`
	RouteID               optional.Optional[string]                `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"conversation",
		"Conversation",
		"",

		"created_at", "Created At",

		"external_id", "External Id",

		"id", "Id",

		"last_activity_at", "Last Activity At",

		"last_resource_number", "Last Resource Number",

		"last_turn_sequence", "Last Turn Sequence",

		"mesh_id", "Mesh Id",

		"mesh_version_id", "Mesh Version Id",

		"notification_channel_id", "Notification Channel Id",

		"owner_access_point_id", "Owner Access Point Id",

		"owner_issuer", "Owner Issuer",

		"owner_subject", "Owner Subject",

		"route_id", "Route Id",

		"tags", "Tags",

		"tracing_enabled", "Tracing Enabled",

		"updated_at", "Updated At",
	)
}
