package trace_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

func setup(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/trace.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := tracemigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("trace migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}

// createTraces makes one snapshot of the mesh version and n traces on it.
func createTraces(t *testing.T, txDB *tx.DB, meshID configuration.MeshID, versionID configuration.MeshVersionID, n int) []trace.TraceID {
	t.Helper()
	ctx := context.Background()

	var ids []trace.TraceID
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		snapshot, err := trace.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
			Name:               fmt.Sprintf("mesh-%d", meshID),
			MeshID:             meshID.Encode(),
			MeshVersionID:      versionID.Encode(),
			MeshVersionOrdinal: 1,
			MeshConfig:         json.RawMessage(`{}`),
			Hash:               fmt.Sprintf("hash-%d-%d", meshID, versionID),
		})
		if err != nil {
			return struct{}{}, err
		}
		for i := range n {
			created, err := trace.NewTraceQueries(txDB).CreateTrace(ctx, &trace.TraceCreateParams{
				ConversationID: fmt.Sprintf("conv-%d-%d-%d", meshID, versionID, i),
				SnapshotID:     snapshot.ID,
				CreatedAt:      time.Now(),
			})
			if err != nil {
				return struct{}{}, err
			}
			ids = append(ids, created.ID)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatalf("create traces: %v", err)
	}
	return ids
}

func createRequests(t *testing.T, txDB *tx.DB, traceID trace.TraceID, requestIDs ...string) {
	t.Helper()
	ctx := context.Background()

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, id := range requestIDs {
			if _, err := trace.NewTraceRequestQueries(txDB).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
				TraceID:               traceID,
				ConversationRequestID: conversation.RequestID(id),
				CreatedAt:             time.Now(),
			}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatalf("create requests: %v", err)
	}
}

func setRequestStatus(t *testing.T, txDB *tx.DB, requestID string, status optional.Optional[trace.TraceRequestStatus]) {
	t.Helper()
	ctx := context.Background()

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, trace.NewTraceRequestQueries(txDB).SetTraceRequestStatus(ctx, conversation.RequestID(requestID), status, nil)
	})
	if err != nil {
		t.Fatalf("set request status: %v", err)
	}
}

type traceFilter struct {
	meshID        optional.Optional[configuration.EncodedMeshID]
	meshVersionID optional.Optional[configuration.EncodedMeshVersionID]
	createdAfter  optional.Optional[time.Time]
	createdBefore optional.Optional[time.Time]
	requestStatus optional.Optional[trace.TraceRequestStatus]
}

// find returns how many traces the filter lists and how many it counts.
func find(t *testing.T, txDB *tx.DB, f traceFilter) (listed, counted int) {
	t.Helper()
	ctx := context.Background()

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		q := trace.NewTraceQueries(txDB)
		rows, err := q.FindAllTraces(ctx, &common.OrderByPageSearchParameters[string, trace.SortColumn]{
			Limit:   optional.Of(100),
			Order:   common.OrderDesc,
			OrderBy: optional.Of(trace.SortColumnCreatedAt),
		}, f.meshID, f.meshVersionID, f.createdAfter, f.createdBefore, f.requestStatus)
		if err != nil {
			return struct{}{}, err
		}
		listed = len(rows)
		counted, err = q.FindAllTracesCount(ctx, optional.Uninitialized[string](), f.meshID, f.meshVersionID, f.createdAfter, f.createdBefore, f.requestStatus)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("find traces: %v", err)
	}
	return listed, counted
}

func TestFindAllTracesFilters(t *testing.T) {
	txDB := setup(t)
	mesh1v10 := createTraces(t, txDB, 1, 10, 2)
	createTraces(t, txDB, 1, 11, 3)
	mesh2 := createTraces(t, txDB, 2, 20, 4)

	createRequests(t, txDB, mesh1v10[0], "rreq_a", "rreq_b", "rreq_c")
	createRequests(t, txDB, mesh1v10[1], "rreq_d")
	createRequests(t, txDB, mesh2[0], "rreq_e")
	createRequests(t, txDB, mesh2[1], "rreq_f")
	createRequests(t, txDB, mesh2[2], "rreq_g")
	// A trace with two matching requests is still one trace.
	setRequestStatus(t, txDB, "rreq_a", optional.Of(trace.TraceRequestStatusComplete))
	setRequestStatus(t, txDB, "rreq_b", optional.Of(trace.TraceRequestStatusComplete))
	setRequestStatus(t, txDB, "rreq_c", optional.Of(trace.TraceRequestStatusCancelled))
	setRequestStatus(t, txDB, "rreq_d", optional.Of(trace.TraceRequestStatusComplete))
	// rreq_e stays active.
	// A request recorded before status was kept has no status.
	setRequestStatus(t, txDB, "rreq_f", optional.Nil[trace.TraceRequestStatus]())
	// The failed request and the cancelled request are on different meshes.
	setRequestStatus(t, txDB, "rreq_g", optional.Of(trace.TraceRequestStatusFailed))

	hourAgo := time.Now().Add(-time.Hour)
	inAnHour := time.Now().Add(time.Hour)

	cases := []struct {
		name   string
		filter traceFilter
		want   int
	}{
		{"no filter", traceFilter{}, 9},
		{"mesh", traceFilter{meshID: optional.Of(configuration.MeshID(1).Encode())}, 5},
		{"mesh version", traceFilter{meshVersionID: optional.Of(configuration.MeshVersionID(11).Encode())}, 3},
		{"mesh and a version of another mesh", traceFilter{
			meshID:        optional.Of(configuration.MeshID(2).Encode()),
			meshVersionID: optional.Of(configuration.MeshVersionID(11).Encode()),
		}, 0},
		{"created after an hour ago", traceFilter{createdAfter: optional.Of(hourAgo)}, 9},
		{"created after an hour from now", traceFilter{createdAfter: optional.Of(inAnHour)}, 0},
		{"created before an hour ago", traceFilter{createdBefore: optional.Of(hourAgo)}, 0},
		{"mesh in a window", traceFilter{
			meshID:        optional.Of(configuration.MeshID(2).Encode()),
			createdAfter:  optional.Of(hourAgo),
			createdBefore: optional.Of(inAnHour),
		}, 4},
		{"complete requests", traceFilter{requestStatus: optional.Of(trace.TraceRequestStatusComplete)}, 2},
		{"cancelled requests", traceFilter{requestStatus: optional.Of(trace.TraceRequestStatusCancelled)}, 1},
		{"active requests", traceFilter{requestStatus: optional.Of(trace.TraceRequestStatusActive)}, 1},
		{"failed requests", traceFilter{requestStatus: optional.Of(trace.TraceRequestStatusFailed)}, 1},
		{"failed requests on the mesh of the cancelled request", traceFilter{
			meshID:        optional.Of(configuration.MeshID(1).Encode()),
			requestStatus: optional.Of(trace.TraceRequestStatusFailed),
		}, 0},
		{"cancelled requests on the mesh of the failed request", traceFilter{
			meshID:        optional.Of(configuration.MeshID(2).Encode()),
			requestStatus: optional.Of(trace.TraceRequestStatusCancelled),
		}, 0},
		{"complete requests on a mesh", traceFilter{
			meshID:        optional.Of(configuration.MeshID(2).Encode()),
			requestStatus: optional.Of(trace.TraceRequestStatusComplete),
		}, 0},
		{"cancelled requests on a mesh", traceFilter{
			meshID:        optional.Of(configuration.MeshID(1).Encode()),
			requestStatus: optional.Of(trace.TraceRequestStatusCancelled),
		}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			listed, counted := find(t, txDB, c.filter)
			if listed != c.want || counted != c.want {
				t.Errorf("listed %d, counted %d; want %d", listed, counted, c.want)
			}
		})
	}
}
