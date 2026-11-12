package runtime

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// BoundarySource resolves boundary targets from the configuration database. It
// reads on every check, so a change applies at once.
type BoundarySource struct {
	db           *tx.DB
	meshes       configuration.MeshQueries
	versions     configuration.MeshVersionQueries
	routes       configuration.RouteQueries
	accessPoints configuration.AccessPointQueries
	boundaries   configuration.BoundaryQueries
	definitions  *BoundaryDefinitions
	compiled     *boundary.Cache
}

func NewBoundarySource(db *tx.DB) *BoundarySource {
	return &BoundarySource{
		db:           db,
		meshes:       configuration.NewMeshQueries(db),
		versions:     configuration.NewMeshVersionQueries(db),
		routes:       configuration.NewRouteQueries(db),
		accessPoints: configuration.NewAccessPointQueries(db),
		boundaries:   configuration.NewBoundaryQueries(db),
		definitions:  NewBoundaryDefinitions(db),
		compiled:     boundary.NewCache(),
	}
}

// ResolveBoundaryTarget returns the mesh version and route a check is on and
// its caller, as rules see them, and the boundaries that apply: the mesh's,
// and those of accessPointID, the access point the conversation is created or
// was created through. routeID and accessPointID are empty when there is
// none.
func (s *BoundarySource) ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error) {
	stored, err := s.StoredBoundaryTarget(ctx, meshVersionID, routeID, accessPointID)
	if err != nil {
		return boundary.Mesh{}, nil, boundary.CallerAttributes{}, nil, err
	}
	boundaries := make([]*boundary.Boundary, 0, len(stored.Boundaries))
	for _, p := range stored.Boundaries {
		compiled, err := s.Compile(ctx, p)
		if err != nil {
			return boundary.Mesh{}, nil, boundary.CallerAttributes{}, nil, err
		}
		boundaries = append(boundaries, compiled)
	}
	return stored.Mesh, stored.Route, boundary.NewCallerAttributes(caller, accessPointID, stored.AccessPointTags), boundaries, nil
}

// Compile returns a stored boundary compiled. It is compiled once for each
// time it is saved, and kept while the cache has room for it.
func (s *BoundarySource) Compile(ctx context.Context, stored *configuration.Boundary) (*boundary.Boundary, error) {
	return s.compiled.Boundary(stored.ID.ExternalRepresentation(), stored.UpdatedAt, func() (*boundary.Definition, error) {
		return s.ReadDefinition(ctx, stored)
	})
}

// StoredBoundaryTarget is a resolved boundary target with the boundaries
// that apply to it, as they are stored. AccessPointTags are the current tags
// of the access point the conversation is created or was created through.
type StoredBoundaryTarget struct {
	Mesh            boundary.Mesh
	Route           *boundary.Route
	AccessPointTags []*common.Tag
	Boundaries      []*configuration.Boundary
}

// ReadDefinition reads a stored boundary's definition, in a transaction of
// its own when the context has none.
func (s *BoundarySource) ReadDefinition(ctx context.Context, stored *configuration.Boundary) (*boundary.Definition, error) {
	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()
	return s.definitions.Read(ctx, stored)
}

// StoredBoundaryTarget is ResolveBoundaryTarget without compiling the boundaries.
func (s *BoundarySource) StoredBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (*StoredBoundaryTarget, error) {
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
	stored := &StoredBoundaryTarget{Mesh: boundary.Mesh{
		ID:           mesh.ID.ExternalRepresentation(),
		Name:         mesh.Name,
		Tags:         boundary.TagMap(mesh.Tags),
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
			stored.Route = &boundary.Route{ID: routeID}
		} else if err != nil {
			return nil, err
		} else {
			stored.Route = &boundary.Route{ID: routeID, Name: route.Name}
		}
	}

	meshBoundaries, err := s.boundaries.FindMeshBoundaries(ctx, mesh.ID)
	if err != nil {
		return nil, err
	}
	stored.Boundaries = meshBoundaries

	if accessPointID != "" {
		parsedAccessPointID, err := common.ParseID[configuration.AccessPoint](accessPointID)
		if err != nil {
			return nil, err
		}
		accessPoint, err := s.accessPoints.GetAccessPoint(ctx, parsedAccessPointID)
		// An access point deleted since the conversation started has no tags
		// and no boundaries.
		if errors.Is(err, sql.ErrNoRows) {
			return stored, nil
		}
		if err != nil {
			return nil, err
		}
		stored.AccessPointTags = accessPoint.Tags
		accessPointBoundaries, err := s.boundaries.FindAccessPointBoundaries(ctx, parsedAccessPointID)
		if err != nil {
			return nil, err
		}
		// A boundary attached to both is checked once.
		for _, attached := range accessPointBoundaries {
			if !slices.ContainsFunc(stored.Boundaries, func(b *configuration.Boundary) bool { return b.ID == attached.ID }) {
				stored.Boundaries = append(stored.Boundaries, attached)
			}
		}
	}
	return stored, nil
}
