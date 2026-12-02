package runtime

import (
	"context"
	"fmt"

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

	weights := make([]int, len(route.Segments))
	for i, segment := range route.Segments {
		weights[i] = segment.Weight
	}
	index, err := configuration.PickRouteSegment(weights)
	if err != nil {
		return nil, fmt.Errorf("route %s: %w", routeID.ExternalRepresentation(), err)
	}

	segment := route.Segments[index]
	if segment.MeshVersionID.HasValue() {
		return rp.meshVersionQueries.GetMeshVersion(ctx, segment.MeshVersionID.Value())
	}
	return rp.meshVersionQueries.GetLatestMeshVersion(ctx, route.MeshID)
}
