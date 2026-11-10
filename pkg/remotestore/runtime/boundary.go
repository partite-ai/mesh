package runtime

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// BoundarySource resolves boundary targets on the configuration server, and
// compiles the boundaries here.
type BoundarySource struct {
	rsc      *remoteStoreClient
	compiled *boundary.Cache
}

// NewBoundarySource returns a source that keeps the boundary targets it
// fetched in cache.
func NewBoundarySource(serverURL *url.URL, apiToken string, cache *ConfigCache) *BoundarySource {
	return &BoundarySource{
		rsc:      &remoteStoreClient{baseURL: serverURL, apiToken: apiToken, cache: cache},
		compiled: boundary.NewCache(),
	}
}

// ResolveBoundaryTarget returns the mesh version and route a check is on and
// its caller, as rules see them, and the boundaries that apply: the mesh's,
// and those of accessPointID, the access point the conversation is created or
// was created through. routeID and accessPointID are empty when there is
// none.
func (s *BoundarySource) ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error) {
	query := url.Values{"mesh_version_id": {meshVersionID}}
	if routeID != "" {
		query.Set("route_id", routeID)
	}
	if accessPointID != "" {
		query.Set("access_point_id", accessPointID)
	}
	var stored remotestore.BoundaryTarget
	if err := s.rsc.Get(ctx, requestInfo{Path: "/boundaries/target", Query: query, Target: &stored}); err != nil {
		return boundary.Mesh{}, nil, boundary.CallerAttributes{}, nil, fmt.Errorf("error fetching boundaries: %w", err)
	}

	boundaries := make([]*boundary.Boundary, 0, len(stored.Boundaries))
	for _, served := range stored.Boundaries {
		compiled, err := s.compiled.Boundary(served.ID, served.UpdatedAt, func() (*boundary.Definition, error) {
			return served.Definition, nil
		})
		if err != nil {
			return boundary.Mesh{}, nil, boundary.CallerAttributes{}, nil, err
		}
		boundaries = append(boundaries, compiled)
	}
	return stored.Mesh, stored.Route, boundary.NewCallerAttributes(caller, accessPointID, stored.AccessPointTags), boundaries, nil
}
