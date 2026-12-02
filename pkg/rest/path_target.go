package rest

import (
	"net/http"
	"strconv"

	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

// pathTargets are the path patterns that name a mesh version or a route. A
// mesh is reached only through one of its versions or its latest version, so
// the latest version is never used by accident.
var pathTargets = []string{
	"/meshes/{mesh_id}/latest",
	"/meshes/{mesh_id}/versions/{version_ordinal}",
	"/meshes/{mesh_id}/version_labels/{version_label}",
	"/routes/{route_id}",
}

// pathTarget is the mesh version or route a request's path names.
type pathTarget struct {
	meshID  optional.Optional[mesh.ID]
	ordinal optional.Optional[int]
	label   optional.Optional[string]
	routeID optional.Optional[mesh.RouteID]
}

// pathTargetOf reads the target of a request matched by one of pathTargets. A
// mesh with neither a version nor a label is its latest version.
func pathTargetOf(r *http.Request) (pathTarget, response) {
	var target pathTarget
	if routeID := r.PathValue("route_id"); routeID != "" {
		target.routeID = optional.Of(mesh.RouteID(routeID))
		return target, nil
	}
	target.meshID = optional.Of(mesh.ID(r.PathValue("mesh_id")))
	if s := r.PathValue("version_ordinal"); s != "" {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return target, parameterErrorResponse{"version_ordinal", "the version must be a number"}
		}
		target.ordinal = optional.Of(int(n))
	}
	if label := r.PathValue("version_label"); label != "" {
		target.label = optional.Of(label)
	}
	return target, nil
}
