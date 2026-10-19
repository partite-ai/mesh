package runtime

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// boundaryTTL bounds how stale cached boundaries may be, so a change reaches this
// node within a few seconds while a busy mesh costs one round trip per few
// seconds rather than per request.
const boundaryTTL = 5 * time.Second

// BoundarySource resolves boundary targets on the configuration server, and
// compiles the boundaries here.
type BoundarySource struct {
	rsc      *remoteStoreClient
	compiled *boundary.Cache

	mu       sync.Mutex
	resolved map[resolvedKey]resolvedTarget
}

type resolvedKey struct {
	meshVersionID, routeID, accessPointID string
}

type resolvedTarget struct {
	mesh            boundary.Mesh
	route           *boundary.Route
	accessPointTags []*common.Tag
	boundaries      []*boundary.Boundary
	at              time.Time
}

func NewBoundarySource(serverURL *url.URL, apiToken string) *BoundarySource {
	return &BoundarySource{
		rsc:      &remoteStoreClient{baseURL: serverURL, apiToken: apiToken},
		compiled: boundary.NewCache(),
		resolved: map[resolvedKey]resolvedTarget{},
	}
}

// ResolveBoundaryTarget returns the mesh version and route a check is on and
// its caller, as rules see them, and the boundaries that apply: the mesh's,
// and those of accessPointID, the access point the conversation is created or
// was created through. routeID and accessPointID are empty when there is
// none.
func (s *BoundarySource) ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error) {
	key := resolvedKey{meshVersionID: meshVersionID, routeID: routeID, accessPointID: accessPointID}
	s.mu.Lock()
	cached, ok := s.resolved[key]
	s.mu.Unlock()
	if ok && time.Since(cached.at) < boundaryTTL {
		return cached.mesh, cached.route, boundary.NewCallerAttributes(caller, accessPointID, cached.accessPointTags), cached.boundaries, nil
	}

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
	for _, document := range stored.Boundaries {
		compiled, err := s.compiled.Boundary(document.ID, document.UpdatedAt, document.Document)
		if err != nil {
			return boundary.Mesh{}, nil, boundary.CallerAttributes{}, nil, err
		}
		boundaries = append(boundaries, compiled)
	}

	s.mu.Lock()
	s.resolved[key] = resolvedTarget{mesh: stored.Mesh, route: stored.Route, accessPointTags: stored.AccessPointTags, boundaries: boundaries, at: time.Now()}
	s.mu.Unlock()
	return stored.Mesh, stored.Route, boundary.NewCallerAttributes(caller, accessPointID, stored.AccessPointTags), boundaries, nil
}
