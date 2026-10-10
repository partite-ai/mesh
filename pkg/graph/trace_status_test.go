package graph

import (
	"context"
	"database/sql"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// TestTraceOfAConversationThatIsNotHere reads a trace whose conversation is
// not in this database, as for a trace sent by a mesh in cloud configuration
// mode. Its status and status data are the ones the mesh reported, and its
// resources read back empty, not as an error. That holds whether its ids
// decode here or not.
func TestTraceOfAConversationThatIsNotHere(t *testing.T) {
	for _, ids := range []struct {
		name                  string
		conversationID        string
		conversationRequestID string
	}{
		{
			name:                  "ids that decode but name no row",
			conversationID:        conversation.ConversationID(999).ExternalRepresentation(),
			conversationRequestID: conversation.ConversationRequestID(999).ExternalRepresentation(),
		},
		{
			name:                  "ids that do not decode",
			conversationID:        "cnv_fromanothermesh",
			conversationRequestID: "crq_fromanothermesh",
		},
	} {
		t.Run(ids.name, func(t *testing.T) {
			ctx := context.Background()
			txDB := setupTraceDB(t)
			r := &Resolver{
				traceQueries:                trace.NewTraceQueries(txDB),
				conversationQueries:         conversation.NewConversationQueries(txDB),
				conversationRequestQueries:  conversation.NewConversationRequestQueries(txDB),
				conversationResourceQueries: conversation.NewConversationResourceQueries(txDB),
			}

			_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				snap, err := trace.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
					Name:       "snapshot",
					MeshConfig: []byte(`{}`),
					Hash:       "hash",
				})
				if err != nil {
					return struct{}{}, err
				}
				tr, err := r.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{
					ConversationID: ids.conversationID,
					SnapshotID:     snap.ID,
				})
				if err != nil {
					return struct{}{}, err
				}
				req, err := trace.NewTraceRequestQueries(txDB).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
					TraceID:               tr.ID,
					ConversationRequestID: convoruntime.RequestID(ids.conversationRequestID),
				})
				if err != nil {
					return struct{}{}, err
				}

				status, err := r.TraceRequest().Status(ctx, req)
				if err != nil || status == nil || *status != model.RequestStatusActive {
					t.Errorf("Status before the request ends = %v, %v; want active", status, err)
				}

				err = trace.NewTraceRequestQueries(txDB).SetTraceRequestStatus(ctx, req.ConversationRequestID,
					optional.Of(trace.TraceRequestStatusCancelled), serializable.VString("stopped"))
				if err != nil {
					return struct{}{}, err
				}
				req, err = trace.NewTraceRequestQueries(txDB).FindByID(ctx, req.ID)
				if err != nil {
					return struct{}{}, err
				}

				status, err = r.TraceRequest().Status(ctx, req)
				if err != nil || status == nil || *status != model.RequestStatusCancelled {
					t.Errorf("Status after cancel = %v, %v; want cancelled", status, err)
				}
				statusData, err := r.TraceRequest().StatusData(ctx, req)
				if err != nil || statusData != serializable.VString("stopped") {
					t.Errorf("StatusData after cancel = %v, %v; want the cancel output", statusData, err)
				}
				resources, err := r.Trace().Resources(ctx, tr)
				if err != nil || len(resources) != 0 {
					t.Errorf("Resources = %v, %v; want none", resources, err)
				}
				return struct{}{}, nil
			})
			if err != nil {
				t.Fatalf("seed: %v", err)
			}
		})
	}
}

func setupTraceDB(t *testing.T) *tx.DB {
	t.Helper()
	dbURL := "file:" + t.TempDir() + "/trace.db?_pragma=foreign_keys(1)"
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
	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}
