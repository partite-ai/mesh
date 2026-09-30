package runtime

import (
	"context"
	"fmt"
	"math/rand/v2"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/modelg"
)

type RouteProvider struct {
	meshVersionQueries configuration.MeshVersionQueries
	routeQueries       configuration.RouteQueries
}

func NewRouteProvider(db modelg.DB) *RouteProvider {
	meshVersionQueries := configuration.NewMeshVersionQueries(db)
	routeQueries := configuration.NewRouteQueries(db)

	return &RouteProvider{meshVersionQueries: meshVersionQueries, routeQueries: routeQueries}
}

// GetRouteVersion picks the mesh version a request on this route is served by.
func (rp *RouteProvider) GetRouteVersion(ctx context.Context, routeID configuration.RouteID) (*configuration.MeshVersion, error) {
	route, err := rp.routeQueries.Get(ctx, routeID)
	if err != nil {
		return nil, err
	}

	total, err := routeTotal(route.Segments)
	if err != nil {
		return nil, fmt.Errorf("route %s: %w", routeID.ExternalRepresentation(), err)
	}

	segment, ok := segmentForChance(route.Segments, rand.IntN(total)+1)
	if !ok {
		// Unreachable: the weights sum to total and the draw is within it.
		return nil, fmt.Errorf("route %s selected no segment", routeID.ExternalRepresentation())
	}

	if segment.MeshVersionID.HasValue() {
		return rp.meshVersionQueries.GetMeshVersion(ctx, segment.MeshVersionID.Value())
	}
	return rp.meshVersionQueries.GetDraftMeshVersion(ctx, route.MeshID)
}

// routeTotal sums a route's weights.
//
// Zero is a valid weight for a segment: it takes no traffic, which is how a version
// stays named in a route without being served. Every segment being zero is not,
// because then the route serves nothing and there is no sensible version to pick.
func routeTotal(segments []configuration.RouteSegment) (int, error) {
	total := 0
	for _, segment := range segments {
		if segment.Weight < 0 {
			return 0, fmt.Errorf("a segment has a negative weight")
		}
		total += segment.Weight
	}
	if total == 0 {
		return 0, fmt.Errorf("every segment is zero, so no version takes any traffic")
	}
	return total, nil
}

// segmentForChance returns the segment a draw lands on, where chance runs from one
// to the total of the weights.
//
// A zero-weight segment can never be returned: it does not move the running total,
// so a draw of at least one always passes over it.
func segmentForChance(segments []configuration.RouteSegment, chance int) (configuration.RouteSegment, bool) {
	cumulative := 0
	for _, segment := range segments {
		cumulative += segment.Weight
		if chance <= cumulative {
			return segment, true
		}
	}
	return configuration.RouteSegment{}, false
}
