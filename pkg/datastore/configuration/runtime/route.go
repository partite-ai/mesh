package runtime

import (
	"context"
	"fmt"
	"math/rand"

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

func (rp *RouteProvider) GetRouteVersion(ctx context.Context, routeID configuration.RouteID) (*configuration.MeshVersion, error) {
	route, err := rp.routeQueries.Get(ctx, routeID)
	if err != nil {
		return nil, err
	}

	if !route.Enabled {
		return rp.meshVersionQueries.GetDraftMeshVersion(ctx, route.MeshID)
	} else {
		total := 0

		for _, segment := range route.Segments {
			if segment.Weight < 0 {
				return nil, fmt.Errorf("negative weight in route segment route_id %d: %w", routeID, err)
			}
			total += segment.Weight
		}

		if total <= 0 {
			return nil, fmt.Errorf("invalid route segment weights route_id %d: %w", routeID, err)
		}

		chance := rand.Intn(total) + 1
		cumulative := 0

		for _, segment := range route.Segments {
			cumulative += segment.Weight

			if chance <= cumulative {
				if segment.MeshVersionID.HasValue() {
					mv, err := rp.meshVersionQueries.GetMeshVersion(ctx, segment.MeshVersionID.Value())
					if err != nil {
						return nil, err
					}

					return mv, nil
				} else {
					return rp.meshVersionQueries.GetDraftMeshVersion(ctx, route.MeshID)
				}
			}
		}
	}

	return nil, nil
}
