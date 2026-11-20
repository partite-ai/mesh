package trace_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A second snapshot with the same hash inserts nothing, and the first one is
// found by its hash.
func TestASnapshotIsWrittenOncePerHash(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	queries := trace.NewTraceSnapshotQueries(txDB)
	create := func() (*trace.TraceSnapshot, error) {
		return tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*trace.TraceSnapshot, error) {
			return queries.CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
				Name:               "mesh",
				MeshID:             "mesh_1",
				MeshVersionID:      "mshv_1",
				MeshVersionOrdinal: 1,
				MeshConfig:         json.RawMessage(`{}`),
				Hash:               "same",
			})
		})
	}

	first, err := create()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := create(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("second insert: err = %v, want no row", err)
	}
	found, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*trace.TraceSnapshotID, error) {
		return queries.GetSnapshotIDByHash(ctx, "same")
	})
	if err != nil || *found != first.ID {
		t.Errorf("found %v, err %v; want %v", found, err, first.ID)
	}
}
