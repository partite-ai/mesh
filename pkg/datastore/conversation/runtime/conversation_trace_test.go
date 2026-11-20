package runtime_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	tracedb "github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite/sqlitex"
)

// TestEndingARequestRecordsItsStatusOnTheTrace ends traced requests with a
// response, with a cancellation and with an error. Each trace request then
// holds how its request ended. The cancelled one holds the cancellation
// output, and the failed one holds the error output.
func TestEndingARequestRecordsItsStatusOnTheTrace(t *testing.T) {
	for _, ending := range []struct {
		outputType     conversation.RequestOutputType
		wantStatus     tracedb.TraceRequestStatus
		wantStatusData bool
	}{
		{conversation.RequestOutputTypeResponse, tracedb.TraceRequestStatusComplete, false},
		{conversation.RequestOutputTypeCancelled, tracedb.TraceRequestStatusCancelled, true},
		{conversation.RequestOutputTypeError, tracedb.TraceRequestStatusFailed, true},
	} {
		t.Run(string(ending.outputType), func(t *testing.T) {
			ctx := context.Background()
			cs, txDB := setupStoreWithTraces(t)
			conv, req := setupRequest(t, ctx, cs, txDB)
			conversationRequestID := conversation.RequestID(req.ID.ExternalRepresentation())
			traceRequest(t, ctx, txDB, conv, conversationRequestID)

			ctx = trace.WithProvider(ctx, trace.NewDBProvider(txDB, false))
			addOutput(t, ctx, cs, txDB, conv, req, ending.outputType, `"the end"`)

			got, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*tracedb.TraceRequest, error) {
				return tracedb.NewTraceRequestQueries(txDB).FindByConversationRequestID(ctx, conversationRequestID)
			})
			if err != nil {
				t.Fatalf("find trace request: %v", err)
			}
			if !got.Status.HasValue() || got.Status.Value() != ending.wantStatus {
				t.Errorf("status = %v, want %s", got.Status, ending.wantStatus)
			}
			if (got.StatusData != nil) != ending.wantStatusData {
				t.Errorf("status data = %v, want present = %v", got.StatusData, ending.wantStatusData)
			}
		})
	}
}

// traceRequest records a trace and a trace request for the conversation
// request, as the runtime does when a traced request starts.
func traceRequest(t *testing.T, ctx context.Context, txDB *tx.DB, conv *runtime.Conversation, conversationRequestID conversation.RequestID) {
	t.Helper()
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		snap, err := tracedb.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &tracedb.TraceSnapshotCreateParams{
			Name:       "snapshot",
			MeshConfig: []byte(`{}`),
			Hash:       "hash",
		})
		if err != nil {
			return struct{}{}, err
		}
		tr, err := tracedb.NewTraceQueries(txDB).CreateTrace(ctx, &tracedb.TraceCreateParams{
			ConversationID: conv.ID(),
			SnapshotID:     snap.ID,
			CreatedAt:      time.Now(),
		})
		if err != nil {
			return struct{}{}, err
		}
		_, err = tracedb.NewTraceRequestQueries(txDB).CreateTraceRequest(ctx, &tracedb.TraceRequestCreateParams{
			TraceID:               tr.ID,
			ConversationRequestID: conversationRequestID,
			CreatedAt:             time.Now(),
		})
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("trace request: %v", err)
	}
}

// setupStoreWithTraces is setupStore with the trace tables in the same
// database, as a local mesh has them.
func setupStoreWithTraces(t *testing.T) (*runtime.ConversationStore, *tx.DB) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/conv.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate conversation: %v", err)
	}
	if err := tracemigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate trace: %v", err)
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

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	txDB := tx.NewDB(txp)
	return runtime.NewConversationStore(txDB, txp.ChangeNotifier(), nil), txDB
}
