package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/optional"
)

// routeResolver builds the part of a Resolver the route reconcile needs, against a
// real database.
func routeTestResolver(t *testing.T) (*Resolver, *tx.DB) {
	t.Helper()

	r, txDB := subscriptionResolver(t)
	r.meshQueries = configuration.NewMeshQueries(txDB)
	r.meshVersionQueries = configuration.NewMeshVersionQueries(txDB)
	r.routeQueries = configuration.NewRouteQueries(txDB)
	r.modelSetQueries = configuration.NewModelSetQueries(txDB)
	return r, txDB
}

// routeTestMesh creates a mesh, along with the model set its first version needs.
func routeTestMesh(t *testing.T, r *Resolver, txDB *tx.DB, name string) common.EntityID[configuration.Mesh] {
	t.Helper()
	modelSetID := testModelSet(t, txDB, name)
	created, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.Mesh, error) {
		return r.meshQueries.CreateMesh(ctx, &configuration.MeshCreateParams{
			Name:       name,
			ModelSetID: modelSetID,
		})
	})
	if err != nil {
		t.Fatalf("CreateMesh: %v", err)
	}
	return created.ID
}

// testModelSet creates a model set, with the provider and profile it needs.
func testModelSet(t *testing.T, txDB *tx.DB, name string) common.EntityID[configuration.ModelSet] {
	t.Helper()
	ctx := context.Background()

	modelSetID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (common.EntityID[configuration.ModelSet], error) {
		providers := configuration.NewModelProviderQueries(txDB)
		provider, err := providers.CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           name + "-provider",
			ProviderType:   configuration.ModelProviderTypeOpenAI,
			ProviderConfig: []byte(`{"apiKey":"k"}`),
		})
		if err != nil {
			return 0, err
		}

		profiles := configuration.NewModelProfileQueries(txDB)
		profile, err := profiles.CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name:          name + "-profile",
			ProviderID:    provider.ID,
			ProfileConfig: []byte(`{"model":"gpt-5"}`),
		})
		if err != nil {
			return 0, err
		}

		sets := configuration.NewModelSetQueries(txDB)
		set, err := sets.CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name:                  name + "-set",
			DefaultModelProfileID: profile.ID,
		})
		if err != nil {
			return 0, err
		}
		return set.ID, nil
	})
	if err != nil {
		t.Fatalf("building a model set: %v", err)
	}
	return modelSetID
}

func routeSetting(id *common.EntityID[configuration.Route], name string, weights ...int) *model.MeshRouteSettings {
	setting := &model.MeshRouteSettings{Name: name}
	if id != nil {
		setting.ID = graphql.OmittableOf(id)
	}
	for _, w := range weights {
		// No mesh version, so every segment names the latest version. That is what
		// a route created alongside a new mesh can reach.
		setting.Segments = append(setting.Segments, &model.NewRouteSegment{Weight: w})
	}
	return setting
}

func appliedRoutes(t *testing.T, r *Resolver, txDB *tx.DB, meshID common.EntityID[configuration.Mesh], settings []*model.MeshRouteSettings) []*configuration.Route {
	t.Helper()

	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.applyMeshRouteSettings(ctx, meshID, settings)
	}); err != nil {
		t.Fatalf("applyMeshRouteSettings: %v", err)
	}

	found, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.Route, error) {
		return r.routeQueries.FindByMesh(ctx, meshID)
	})
	if err != nil {
		t.Fatalf("FindAll: %v", err)
	}
	return found
}

// One save creates, updates and deletes, so shifting traffic is one call rather
// than a series that can half-fail and leave a split that does not add up.
func TestApplyMeshRouteSettingsReconcilesTheWholeSet(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "routed")

	routes := appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{
		routeSetting(nil, "canary", 10, 90),
		routeSetting(nil, "all-latest", 100),
	})
	if len(routes) != 2 {
		t.Fatalf("expected two routes, got %d", len(routes))
	}

	canary, allLatest := routes[0], routes[1]
	if canary.Name != "canary" || len(canary.Segments) != 2 {
		t.Fatalf("got %+v", canary)
	}

	// Updating one and dropping the other.
	routes = appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{
		routeSetting(&canary.ID, "canary", 0, 100),
	})
	if len(routes) != 1 || routes[0].ID != canary.ID {
		t.Fatalf("expected only the canary route to remain, got %d", len(routes))
	}
	// A zero segment survives the round trip: it is a real weight, not an absence.
	if routes[0].Segments[0].Weight != 0 || routes[0].Segments[1].Weight != 100 {
		t.Fatalf("expected the zero weight to be stored, got %+v", routes[0].Segments)
	}
	_ = allLatest
}

// Omitting the field leaves the routes alone; an empty list clears them.
func TestApplyMeshRouteSettingsDistinguishesEmptyFromAbsent(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "routed")

	appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{routeSetting(nil, "only", 100)})

	if routes := appliedRoutes(t, r, txDB, meshID, nil); len(routes) != 1 {
		t.Fatalf("omitting the field must leave routes alone, got %d", len(routes))
	}
	if routes := appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{}); len(routes) != 0 {
		t.Fatalf("an empty list must clear routes, got %d", len(routes))
	}
}

// A split that does not add up is refused, on the way in rather than when a request
// tries to use it.
func TestApplyMeshRouteSettingsRejectsASplitThatDoesNotAddUp(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "routed")

	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.applyMeshRouteSettings(ctx, meshID, []*model.MeshRouteSettings{
			routeSetting(nil, "wrong", 10, 10),
		})
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "must equal 100") {
		t.Fatalf("expected the total to be named, got %v", err)
	}
	// And the route it names, so an operator knows which one.
	if !strings.Contains(err.Error(), "wrong") {
		t.Fatalf("expected the route's name in the error, got %v", err)
	}
}

// Naming another mesh's route would otherwise move it by side effect.
func TestApplyMeshRouteSettingsRejectsAForeignRoute(t *testing.T) {
	r, txDB := routeTestResolver(t)
	mine := routeTestMesh(t, r, txDB, "mine")
	theirs := routeTestMesh(t, r, txDB, "theirs")

	others := appliedRoutes(t, r, txDB, theirs, []*model.MeshRouteSettings{routeSetting(nil, "theirs", 100)})

	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.applyMeshRouteSettings(ctx, mine, []*model.MeshRouteSettings{
			routeSetting(&others[0].ID, "stolen", 100),
		})
	})
	if err == nil {
		t.Fatal("expected naming another mesh's route to be refused")
	}
	if !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("expected an ownership error, got %v", err)
	}
}

// A zero segment is accepted, which is the point: a version stays named in a route
// without being served.
func TestApplyMeshRouteSettingsAcceptsAZeroSegment(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "routed")

	routes := appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{
		routeSetting(nil, "held-back", 0, 0, 100),
	})
	if len(routes) != 1 {
		t.Fatalf("expected one route, got %d", len(routes))
	}
	if len(routes[0].Segments) != 3 {
		t.Fatalf("expected three segments, got %d", len(routes[0].Segments))
	}
	if routes[0].Segments[0].Weight != 0 || routes[0].Segments[1].Weight != 0 {
		t.Fatalf("expected the zero segments to be kept, got %+v", routes[0].Segments)
	}
}

// A mesh returns its own routes, so reading a mesh and reading its traffic split is
// one query rather than two.
func TestMeshReturnsItsRoutes(t *testing.T) {
	r, txDB := routeTestResolver(t)
	mine := routeTestMesh(t, r, txDB, "mine")
	theirs := routeTestMesh(t, r, txDB, "theirs")

	appliedRoutes(t, r, txDB, mine, []*model.MeshRouteSettings{
		routeSetting(nil, "canary", 10, 90),
		routeSetting(nil, "all-latest", 100),
	})
	appliedRoutes(t, r, txDB, theirs, []*model.MeshRouteSettings{
		routeSetting(nil, "not-mine", 100),
	})

	resolver := &meshResolver{r}
	routes, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.Route, error) {
		return resolver.Routes(ctx, &configuration.Mesh{ID: mine})
	})
	if err != nil {
		t.Fatalf("Routes: %v", err)
	}

	if len(routes) != 2 {
		t.Fatalf("expected the mesh's two routes, got %d", len(routes))
	}
	for _, route := range routes {
		if route.MeshID != mine {
			t.Fatalf("route %q belongs to another mesh", route.Name)
		}
		// Another mesh's route must not leak in.
		if route.Name == "not-mine" {
			t.Fatal("another mesh's route was returned")
		}
	}
}

// Paging through a mesh's routes one at a time visits each once, in order.
func TestRoutesPageByTheCursor(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "paged")
	appliedRoutes(t, r, txDB, meshID, []*model.MeshRouteSettings{
		routeSetting(nil, "c", 100), routeSetting(nil, "a", 100), routeSetting(nil, "b", 100),
	})
	adapter := &routePaginatedQueryAdapter{q: r.routeQueries, meshID: optional.Of(meshID), order: model.OrderAsc, orderBy: model.RouteOrderByName}

	var visited []string
	var cursor optional.Optional[string]
	for range 5 {
		page, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (common.PagedRowSet[configuration.Route, string], error) {
			return adapter.List(ctx, &common.PageParameters[string]{Cursor: cursor, Limit: optional.Of(1)})
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		visited = append(visited, page[0].Row.Name)
		if page[0].IsLast {
			break
		}
		cursor = optional.Of(page[0].Cursor)
	}
	if strings.Join(visited, ",") != "a,b,c" {
		t.Errorf("paging visited %v, want a, b, c", visited)
	}
}
