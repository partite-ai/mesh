package runtime

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/policy"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// policyTTL bounds how stale cached policies may be, so a change reaches this
// node within a few seconds while a busy mesh costs one round trip per few
// seconds rather than per request.
const policyTTL = 5 * time.Second

// PolicySource resolves policy targets on the configuration server, and
// compiles the policies here.
type PolicySource struct {
	rsc      *remoteStoreClient
	compiled *policy.Cache

	mu       sync.Mutex
	resolved map[resolvedKey]resolvedTarget
}

type resolvedKey struct {
	meshVersionID, routeID, accessPointID string
}

type resolvedTarget struct {
	mesh  policy.Mesh
	route *policy.Route
	sets  []policy.Set
	at    time.Time
}

func NewPolicySource(serverURL *url.URL, apiToken string) *PolicySource {
	return &PolicySource{
		rsc:      &remoteStoreClient{baseURL: serverURL, apiToken: apiToken},
		compiled: policy.NewCache(),
		resolved: map[resolvedKey]resolvedTarget{},
	}
}

// ResolvePolicyTarget returns the mesh version and route a check is on, as
// rules see them, and the policy sets that apply for a caller through
// accessPointID, in the order they are checked. routeID and accessPointID
// are empty when there is none.
func (s *PolicySource) ResolvePolicyTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (policy.Mesh, *policy.Route, []policy.Set, error) {
	key := resolvedKey{meshVersionID: meshVersionID, routeID: routeID, accessPointID: accessPointID}
	s.mu.Lock()
	cached, ok := s.resolved[key]
	s.mu.Unlock()
	if ok && time.Since(cached.at) < policyTTL {
		return cached.mesh, cached.route, cached.sets, nil
	}

	query := url.Values{"mesh_version_id": {meshVersionID}}
	if routeID != "" {
		query.Set("route_id", routeID)
	}
	if accessPointID != "" {
		query.Set("access_point_id", accessPointID)
	}
	var stored remotestore.PolicyTarget
	if err := s.rsc.Get(ctx, requestInfo{Path: "/policies/target", Query: query, Target: &stored}); err != nil {
		return policy.Mesh{}, nil, nil, fmt.Errorf("error fetching policies: %w", err)
	}

	sets := make([]policy.Set, 0, len(stored.Sets))
	for _, storedSet := range stored.Sets {
		set := policy.Set{SetRef: storedSet.SetRef}
		for _, document := range storedSet.Policies {
			compiled, err := s.compiled.Policy(document.ID, document.UpdatedAt, document.Document)
			if err != nil {
				return policy.Mesh{}, nil, nil, err
			}
			set.Policies = append(set.Policies, compiled)
		}
		sets = append(sets, set)
	}

	s.mu.Lock()
	s.resolved[key] = resolvedTarget{mesh: stored.Mesh, route: stored.Route, sets: sets, at: time.Now()}
	s.mu.Unlock()
	return stored.Mesh, stored.Route, sets, nil
}
