// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type RouteCreateParams struct {
	Name        string
	Description optional.Optional[string]
	MeshID      MeshID         `modelg:"immutable"`
	Segments    []RouteSegment `modelg:"converter:json"`
}

type RouteUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	Segments    optional.Optional[[]RouteSegment] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"route",
		"Route",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"mesh_id", "Mesh Id",

		"name", "Name",

		"segments", "Segments",

		"updated_at", "Updated At",
	)
}
