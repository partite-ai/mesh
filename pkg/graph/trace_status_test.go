package graph

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"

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
				db:                          txDB,
				traceQueries:                trace.NewTraceQueries(txDB),
				requestQueries:              trace.NewTraceRequestQueries(txDB),
				conversationQueries:         conversation.NewConversationQueries(txDB),
				conversationRequestQueries:  conversation.NewConversationRequestQueries(txDB),
				conversationResourceQueries: conversation.NewConversationResourceQueries(txDB),
			}

			var tr *trace.Trace
			var req *trace.TraceRequest
			_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				snap, err := trace.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
					Name:       "snapshot",
					MeshConfig: []byte(`{}`),
					Hash:       "hash",
				})
				if err != nil {
					return struct{}{}, err
				}
				tr, err = r.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{
					ConversationID: ids.conversationID,
					SnapshotID:     snap.ID,
					CreatedAt:      time.Now(),
				})
				if err != nil {
					return struct{}{}, err
				}
				req, err = r.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
					TraceID:               tr.ID,
					ConversationRequestID: convoruntime.RequestID(ids.conversationRequestID),
					CreatedAt:             time.Now(),
				})
				return struct{}{}, err
			})
			if err != nil {
				t.Fatalf("seed: %v", err)
			}

			status, statusData := traceRequestStatus(t, r, tr)
			if status == nil || *status != "ACTIVE" {
				t.Errorf("status before the request ends = %v; want ACTIVE", status)
			}

			_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, r.requestQueries.SetTraceRequestStatus(ctx, req.ConversationRequestID,
					optional.Of(trace.TraceRequestStatusCancelled), serializable.VString("stopped"))
			})
			if err != nil {
				t.Fatalf("cancel: %v", err)
			}

			status, statusData = traceRequestStatus(t, r, tr)
			if status == nil || *status != "CANCELLED" {
				t.Errorf("status after cancel = %v; want CANCELLED", status)
			}
			if statusData != "stopped" {
				t.Errorf("status data after cancel = %v; want the cancel output", statusData)
			}

			_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, r.requestQueries.SetTraceRequestStatus(ctx, req.ConversationRequestID,
					optional.Of(trace.TraceRequestStatusFailed), serializable.VString("broke"))
			})
			if err != nil {
				t.Fatalf("fail: %v", err)
			}

			status, statusData = traceRequestStatus(t, r, tr)
			if status == nil || *status != "FAILED" {
				t.Errorf("status after failure = %v; want FAILED", status)
			}
			if statusData != "broke" {
				t.Errorf("status data after failure = %v; want the error output", statusData)
			}

			_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				resources, err := r.Trace().Resources(ctx, tr)
				if err != nil || len(resources) != 0 {
					t.Errorf("Resources = %v, %v; want none", resources, err)
				}
				return struct{}{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestTraceOfAFailedRequestOfAConversationThatIsHere reads a trace whose
// conversation is in this database. A request that ended with an error is
// FAILED, and its status data is the error output.
func TestTraceOfAFailedRequestOfAConversationThatIsHere(t *testing.T) {
	ctx := context.Background()
	txDB := setupTraceDB(t)
	r := &Resolver{
		db:                         txDB,
		traceQueries:               trace.NewTraceQueries(txDB),
		requestQueries:             trace.NewTraceRequestQueries(txDB),
		conversationRequestQueries: conversation.NewConversationRequestQueries(txDB),
		requestOutputQueries:       conversation.NewConversationRequestOutputQueries(txDB),
	}

	var tr *trace.Trace
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		conv, err := conversation.NewConversationQueries(txDB).CreateConversation(ctx, &conversation.ConversationCreateParams{
			MeshID:        "mesh",
			MeshVersionID: "version",
		})
		if err != nil {
			return struct{}{}, err
		}
		convReq, err := r.conversationRequestQueries.CreateConversationRequest(ctx, &conversation.ConversationRequestCreateParams{
			ConversationID: conv.ID,
			Request:        serializable.VString("request"),
			Status:         conversation.ConversationRequestStatusFailed,
		})
		if err != nil {
			return struct{}{}, err
		}
		if _, err := r.requestOutputQueries.CreateConversationRequestOutput(ctx, conv.ID, convReq.ID, convoruntime.RequestOutputTypeError,
			serializable.VString("broke"), nil, optional.Nil[conversation.ConversationRequestOutputID]()); err != nil {
			return struct{}{}, err
		}
		snap, err := trace.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
			Name:       "snapshot",
			MeshConfig: []byte(`{}`),
			Hash:       "hash",
		})
		if err != nil {
			return struct{}{}, err
		}
		tr, err = r.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{
			ConversationID: conv.ID.ExternalRepresentation(),
			SnapshotID:     snap.ID,
			CreatedAt:      time.Now(),
		})
		if err != nil {
			return struct{}{}, err
		}
		_, err = r.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
			TraceID:               tr.ID,
			ConversationRequestID: convoruntime.RequestID(convReq.ID.ExternalRepresentation()),
			CreatedAt:             time.Now(),
		})
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	status, statusData := traceRequestStatus(t, r, tr)
	if status == nil || *status != "FAILED" {
		t.Errorf("status = %v; want FAILED", status)
	}
	if statusData != "broke" {
		t.Errorf("status data = %v; want the error output", statusData)
	}
}

// TestTraceRequestStatusOfFailed maps the GraphQL status FAILED to the trace
// request status that the trace filter matches.
func TestTraceRequestStatusOfFailed(t *testing.T) {
	got, err := traceRequestStatusOf(model.RequestStatusFailed)
	if err != nil || got != trace.TraceRequestStatusFailed {
		t.Errorf("traceRequestStatusOf(FAILED) = %v, %v; want failed", got, err)
	}
}

// traceRequestStatus reads the status and status data of the one request of
// tr through GraphQL.
func traceRequestStatus(t *testing.T, r *Resolver, tr *trace.Trace) (*string, any) {
	t.Helper()
	var resp struct {
		Trace struct {
			Requests []struct {
				Status     *string
				StatusData any
			}
		}
	}
	graphQLClient(r).MustPost(`query($id: TraceID!) { trace(id: $id) { requests { status statusData } } }`,
		&resp, client.Var("id", tr.ID.ExternalRepresentation()))
	if len(resp.Trace.Requests) != 1 {
		t.Fatalf("requests = %+v, want one", resp.Trace.Requests)
	}
	return resp.Trace.Requests[0].Status, resp.Trace.Requests[0].StatusData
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
