// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type RouteCreateParams struct {
	Name        string
	Description optional.Optional[string]
	Enabled     bool
	MeshID      MeshID         `modelg:"immutable"`
	Segments    []RouteSegment `modelg:"converter:json"`
}

type RouteUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	Enabled     optional.Optional[bool]
	Segments    optional.Optional[[]RouteSegment] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"route",
		"Route",
		"",

		"created_at", "Created At",

		"description", "Description",

		"enabled", "Enabled",

		"id", "Id",

		"mesh_id", "Mesh Id",

		"name", "Name",

		"segments", "Segments",

		"updated_at", "Updated At",
	)
}
