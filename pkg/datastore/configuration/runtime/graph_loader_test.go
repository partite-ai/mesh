package runtime

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/meshgraph/meshgraphtest"
	"github.com/partite-ai/mesh/pkg/trace"
)

func TestTheGraphOfAMeshVersionHasEverythingItsAgentsAreGiven(t *testing.T) {
	db := migratedTestDB(t)
	ctx, _, done, err := db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	meshVersion := meshgraphtest.StoreSupportMesh(t, ctx, db)
	graph, err := NewMeshGraphLoader(db).LoadMeshVersionGraph(ctx, meshVersion)
	if err != nil {
		t.Fatal(err)
	}
	meshgraphtest.CheckSupportMeshGraph(t, graph)
}

func TestTheSnapshotOfAMeshVersionIsWhatATraceRecords(t *testing.T) {
	db := migratedTestDB(t)
	ctx, _, done, err := db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	meshVersion := meshgraphtest.StoreSupportMesh(t, ctx, db)
	snapshot, err := trace.NewMeshSnapshotLoader(db).LoadMeshSnapshot(ctx, meshVersion.ID)
	if err != nil {
		t.Fatal(err)
	}
	meshgraphtest.CheckSupportMeshSnapshot(t, meshVersion, snapshot)
}
