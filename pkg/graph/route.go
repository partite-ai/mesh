package graph

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/optional"
)

// validatedRouteSegments reads a route's segments and checks they describe a split
// that can be served.
//
// The weights are percentages and have to total 100. A segment of zero is fine — it
// takes no traffic, which is how a version stays named in a route without being
// served — but they cannot all be zero, since then the route serves nothing. The
// required total of 100 already rules that out.
func (r *Resolver) validatedRouteSegments(
	ctx context.Context,
	meshID common.EntityID[configuration.Mesh],
	input []*model.NewRouteSegment,
) ([]configuration.RouteSegment, error) {
	segments, err := routeSegmentsFromInput(input)
	if err != nil {
		return nil, err
	}

	total := 0
	for _, segment := range segments {
		if segment.Weight < 0 {
			return nil, fmt.Errorf("a route segment cannot have a negative weight")
		}
		total += segment.Weight

		if segment.MeshVersionID.HasValue() {
			isValid, err := r.meshVersionQueries.IsMeshVersion(ctx, meshID, segment.MeshVersionID.Value())
			if err != nil {
				return nil, err
			}
			if !isValid {
				return nil, fmt.Errorf("mesh_version (%v) invalid for mesh_id %v", segment.MeshVersionID.Value(), meshID)
			}
		}
	}

	if total != 100 {
		return nil, fmt.Errorf("the total of all route segments must equal 100")
	}
	return segments, nil
}

// applyMeshRouteSettings reconciles a mesh's routes against the list a save
// supplied.
//
// The list is the whole set: a route with an id is updated, one without an id is
// created, and a route the list leaves out is deleted. A nil list means the field
// was omitted and the routes are left alone.
//
// Saving routes with the mesh makes shifting traffic one call, rather than a series
// that can half-fail and leave a split that does not add up to 100.
func (r *Resolver) applyMeshRouteSettings(
	ctx context.Context,
	meshID common.EntityID[configuration.Mesh],
	settings []*model.MeshRouteSettings,
) error {
	if settings == nil {
		return nil
	}

	existing, err := r.routeQueries.FindByMesh(ctx, meshID)
	if err != nil {
		return fmt.Errorf("failed to read the mesh's routes: %w", err)
	}

	known := map[common.EntityID[configuration.Route]]bool{}
	for _, route := range existing {
		known[route.ID] = true
	}

	kept := map[common.EntityID[configuration.Route]]bool{}
	for _, item := range settings {
		if item == nil {
			continue
		}

		segments, err := r.validatedRouteSegments(ctx, meshID, item.Segments)
		if err != nil {
			return fmt.Errorf("route %q: %w", item.Name, err)
		}

		id := item.ID.Value()
		if id == nil {
			_, err := r.routeQueries.Create(ctx, &configuration.RouteCreateParams{
				Name:        item.Name,
				Description: OptOfOmittable(item.Description),
				MeshID:      meshID,
				Segments:    segments,
			})
			if err != nil {
				return fmt.Errorf("failed to create route %q: %w", item.Name, err)
			}
			continue
		}

		// Naming another mesh's route would otherwise move it here by side effect.
		if !known[*id] {
			return fmt.Errorf("route %s does not belong to this mesh", id.ExternalRepresentation())
		}
		kept[*id] = true

		_, err = r.routeQueries.Update(ctx, *id, &configuration.RouteUpdateParams{
			Name:        optional.Of(item.Name),
			Description: OptOfOmittable(item.Description),
			Segments:    optional.Of(segments),
		})
		if err != nil {
			return fmt.Errorf("failed to update route %s: %w", id.ExternalRepresentation(), err)
		}
	}

	// Delete each route the list left out.
	for _, route := range existing {
		if kept[route.ID] {
			continue
		}
		if err := r.routeQueries.Delete(ctx, route.ID); err != nil {
			return fmt.Errorf("failed to delete route %s: %w", route.ID.ExternalRepresentation(), err)
		}
	}
	return nil
}
