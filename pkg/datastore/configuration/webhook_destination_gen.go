// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type WebhookDestinationCreateParams struct {
	Name             string
	Description      optional.Optional[string]
	MeshID           MeshID
	RouteID          optional.Optional[MeshID]
	MeshVersionLabel optional.Optional[string]
	InputName        string
}

type WebhookDestinationUpdateParams struct {
	Name             optional.Optional[string]
	Description      optional.Optional[string]
	MeshID           optional.Optional[MeshID]
	RouteID          optional.Optional[MeshID]
	MeshVersionLabel optional.Optional[string]
	InputName        optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"webhook_destination",
		"Webhook Destination",
		"",

		"created_at", "Created At",

		"description", "Description",

		"external_id", "External Id",

		"id", "Id",

		"input_name", "Input Name",

		"mesh_id", "Mesh Id",

		"mesh_version_label", "Mesh Version Label",

		"name", "Name",

		"route_id", "Route Id",

		"updated_at", "Updated At",
	)
}
