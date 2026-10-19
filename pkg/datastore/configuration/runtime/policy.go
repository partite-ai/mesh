package runtime

import (
	"context"
	"database/sql"
	"errors"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/policy"
)

// The kinds of policy set, by what the policies are attached to.
const (
	MeshPolicySet        = "mesh"
	AccessPointPolicySet = "access_point"
)

// PolicySource resolves policy targets from the configuration database. It
// reads on every check, so a change applies at once.
type PolicySource struct {
	db       *tx.DB
	meshes   configuration.MeshQueries
	versions configuration.MeshVersionQueries
	routes   configuration.RouteQueries
	policies configuration.PolicyQueries
	compiled *policy.Cache
}

func NewPolicySource(db *tx.DB) *PolicySource {
	return &PolicySource{
		db:       db,
		meshes:   configuration.NewMeshQueries(db),
		versions: configuration.NewMeshVersionQueries(db),
		routes:   configuration.NewRouteQueries(db),
		policies: configuration.NewPolicyQueries(db),
		compiled: policy.NewCache(),
	}
}

// ResolvePolicyTarget returns the mesh version and route a check is on, as
// rules see them, and the policy sets that apply for a caller through
// accessPointID, in the order they are checked. routeID and accessPointID
// are empty when there is none.
func (s *PolicySource) ResolvePolicyTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (policy.Mesh, *policy.Route, []policy.Set, error) {
	stored, err := s.StoredPolicyTarget(ctx, meshVersionID, routeID, accessPointID)
	if err != nil {
		return policy.Mesh{}, nil, nil, err
	}
	sets := make([]policy.Set, 0, len(stored.Sets))
	for _, storedSet := range stored.Sets {
		set := policy.Set{SetRef: storedSet.SetRef}
		for _, p := range storedSet.Policies {
			compiled, err := s.compiled.Policy(p.ID.ExternalRepresentation(), p.UpdatedAt, p.Document)
			if err != nil {
				return policy.Mesh{}, nil, nil, err
			}
			set.Policies = append(set.Policies, compiled)
		}
		sets = append(sets, set)
	}
	return stored.Mesh, stored.Route, sets, nil
}

// StoredPolicyTarget is a resolved policy target with the policy sets that
// apply to it, the policies as they are stored.
type StoredPolicyTarget struct {
	Mesh  policy.Mesh
	Route *policy.Route
	Sets  []StoredPolicySet
}

// StoredPolicySet is a policy set with its policies as they are stored.
type StoredPolicySet struct {
	policy.SetRef
	Policies []*configuration.Policy
}

// StoredPolicyTarget is ResolvePolicyTarget without compiling the policies.
func (s *PolicySource) StoredPolicyTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (*StoredPolicyTarget, error) {
	versionID, err := common.ParseID[configuration.MeshVersion](meshVersionID)
	if err != nil {
		return nil, err
	}

	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	version, err := s.versions.GetMeshVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	mesh, err := s.meshes.GetMesh(ctx, version.MeshID)
	if err != nil {
		return nil, err
	}
	stored := &StoredPolicyTarget{Mesh: policy.Mesh{
		ID:           mesh.ID.ExternalRepresentation(),
		Name:         mesh.Name,
		Tags:         policy.TagMap(mesh.Tags),
		Version:      version.Ordinal,
		VersionLabel: version.Label.Value(),
		Draft:        version.IsDraft,
	}}

	if routeID != "" {
		parsedRouteID, err := common.ParseID[configuration.Route](routeID)
		if err != nil {
			return nil, err
		}
		route, err := s.routes.Get(ctx, parsedRouteID)
		// A route deleted since the conversation started still names it.
		if errors.Is(err, sql.ErrNoRows) {
			stored.Route = &policy.Route{ID: routeID}
		} else if err != nil {
			return nil, err
		} else {
			stored.Route = &policy.Route{ID: routeID, Name: route.Name}
		}
	}

	meshPolicies, err := s.policies.FindMeshPolicies(ctx, mesh.ID)
	if err != nil {
		return nil, err
	}
	stored.Sets = append(stored.Sets, StoredPolicySet{
		SetRef:   policy.SetRef{Kind: MeshPolicySet, ID: stored.Mesh.ID},
		Policies: meshPolicies,
	})

	if accessPointID != "" {
		parsedAccessPointID, err := common.ParseID[configuration.AccessPoint](accessPointID)
		if err != nil {
			return nil, err
		}
		accessPointPolicies, err := s.policies.FindAccessPointPolicies(ctx, parsedAccessPointID)
		if err != nil {
			return nil, err
		}
		stored.Sets = append(stored.Sets, StoredPolicySet{
			SetRef:   policy.SetRef{Kind: AccessPointPolicySet, ID: accessPointID},
			Policies: accessPointPolicies,
		})
	}
	return stored, nil
}
