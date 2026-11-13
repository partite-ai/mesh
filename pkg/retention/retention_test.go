package retention_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	tracedb "github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	"github.com/partite-ai/mesh/pkg/retention"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
)

var registerStdlibOnce sync.Once

// twoDaysAgo is before the cutoff of a one day retention.
var twoDaysAgo = time.Now().Add(-48 * time.Hour)

// An idle conversation is deleted with its requests, the cleanup removes the
// data of its workspaces, and its trace is kept. A conversation with a recent request is
// kept, though it was started long ago.
func TestWorkerDeletesIdleConversations(t *testing.T) {
	db, fsBackend, fsRoot := setup(t)
	ctx := context.Background()

	idle := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	active := createConversation(t, db, twoDaysAgo, time.Now())
	createTrace(t, db, idle, "snapshot", twoDaysAgo)
	for _, c := range []*convdb.Conversation{idle, active} {
		addWorkspaceData(t, db, fsBackend, c)
	}

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil), 24*time.Hour, 0).RunOnce(ctx)
	retention.NewConversationCleanup(db, fsBackend).RunOnce(ctx)

	inTx(t, db, func(ctx context.Context) error {
		conversations := convdb.NewConversationQueries(db)
		if _, err := conversations.GetConversation(ctx, idle.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("idle conversation: err = %v, want it deleted", err)
		}
		if _, err := conversations.GetConversation(ctx, active.ID); err != nil {
			t.Errorf("active conversation: %v", err)
		}
		requests, err := convdb.NewConversationRequestQueries(db).FindConversationRequestsByConversationID(ctx, idle.ID)
		if err != nil {
			return err
		}
		if len(requests) != 0 {
			t.Errorf("idle conversation has %d requests left", len(requests))
		}
		if _, err := tracedb.NewTraceQueries(db).FindTraceByConversationID(ctx, idle.ID.ExternalRepresentation()); err != nil {
			t.Errorf("trace of the idle conversation: %v", err)
		}
		pending, err := convdb.NewConversationPendingDeleteQueries(db).ClaimConversationPendingDeletes(ctx, time.Now().Add(time.Hour), 100, 100)
		if err != nil {
			return err
		}
		if len(pending) != 0 {
			t.Errorf("%d pending deletes left", len(pending))
		}
		kv := convdb.NewWorkspaceKVQueries(db)
		if _, err := kv.Get(ctx, kvNamespace(idle), "k"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("idle conversation's workspace KV: err = %v, want it deleted", err)
		}
		if _, err := kv.Get(ctx, kvNamespace(active), "k"); err != nil {
			t.Errorf("active conversation's workspace KV: %v", err)
		}
		return nil
	})

	if _, err := os.Stat(filepath.Join(fsRoot, "conversations", idle.ID.ExternalRepresentation())); !os.IsNotExist(err) {
		t.Errorf("idle conversation's files: err = %v, want them removed", err)
	}
	if _, err := os.Stat(filepath.Join(fsRoot, "conversations", active.ID.ExternalRepresentation(), "1")); err != nil {
		t.Errorf("active conversation's files: %v", err)
	}
}

// An idle trace is deleted, and so is a snapshot no trace uses after that. A
// trace with a recent request is kept with its snapshot.
func TestWorkerDeletesIdleTraces(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()

	idleConversation := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	activeConversation := createConversation(t, db, twoDaysAgo, time.Now())
	idle := createTrace(t, db, idleConversation, "idle", twoDaysAgo)
	active := createTrace(t, db, activeConversation, "active", time.Now())

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil), 0, 24*time.Hour).RunOnce(ctx)

	inTx(t, db, func(ctx context.Context) error {
		traces := tracedb.NewTraceQueries(db)
		if _, err := traces.FindTraceByID(ctx, idle.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("idle trace: err = %v, want it deleted", err)
		}
		if _, err := traces.FindTraceByID(ctx, active.ID); err != nil {
			t.Errorf("active trace: %v", err)
		}
		snapshots := tracedb.NewTraceSnapshotQueries(db)
		if _, err := snapshots.GetByID(ctx, idle.SnapshotID); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("idle trace's snapshot: err = %v, want it deleted", err)
		}
		if _, err := snapshots.GetByID(ctx, active.SnapshotID); err != nil {
			t.Errorf("active trace's snapshot: %v", err)
		}
		if _, err := convdb.NewConversationQueries(db).GetConversation(ctx, idleConversation.ID); err != nil {
			t.Errorf("conversation of the idle trace: %v", err)
		}
		return nil
	})
}

// An asset is deleted as soon as no resource names it, when the conversations
// whose resources named it are deleted, however recently it was stored. One no
// resource has named is deleted a day after it was stored. An asset a live
// conversation's resource names is kept, even if a deleted conversation's
// resource named it too.
func TestWorkerDeletesUnlinkedAssets(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()

	idle := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	active := createConversation(t, db, twoDaysAgo, time.Now())
	ofIdle := createAsset(t, db, twoDaysAgo, idle)
	recentOfIdle := createAsset(t, db, time.Now(), idle)
	ofActive := createAsset(t, db, twoDaysAgo, active)
	ofBoth := createAsset(t, db, twoDaysAgo, idle, active)
	neverLinked := createAsset(t, db, twoDaysAgo)
	recentNeverLinked := createAsset(t, db, time.Now())

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil), 24*time.Hour, 0).RunOnce(ctx)

	inTx(t, db, func(ctx context.Context) error {
		assets := convdb.NewAssetQueries(db)
		for id, want := range map[convdb.AssetID]bool{
			ofIdle:            false,
			recentOfIdle:      false,
			ofActive:          true,
			ofBoth:            true,
			neverLinked:       false,
			recentNeverLinked: true,
		} {
			_, err := assets.GetAssetInfo(ctx, id)
			if errors.Is(err, sql.ErrNoRows) == want {
				t.Errorf("asset %d: kept = %v, want %v (err = %v)", id, !want, want, err)
			}
		}
		return nil
	})
}

// A conversation idle for two days is kept once a request is added to it, or
// an output of a request it has, and so is a trace once a request is added.
func TestAddingToAnIdleConversationOrTraceKeepsIt(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()

	requested := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	answered := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	traced := createTrace(t, db, createConversation(t, db, twoDaysAgo, time.Now()), "snapshot", twoDaysAgo)
	inTx(t, db, func(ctx context.Context) error {
		if _, err := convdb.NewConversationRequestQueries(db).CreateConversationRequest(ctx, &convdb.ConversationRequestCreateParams{
			ConversationID: requested.ID,
			Request:        serializable.VString("again"),
			Status:         convdb.ConversationRequestComplete,
		}); err != nil {
			return err
		}
		requests, err := convdb.NewConversationRequestQueries(db).FindConversationRequestsByConversationID(ctx, answered.ID)
		if err != nil {
			return err
		}
		if _, err := convdb.NewConversationRequestOutputQueries(db).CreateConversationRequestOutput(ctx, answered.ID, requests[0].ID,
			conversation.RequestOutputTypeResponse, serializable.VString("later"), nil, optional.Nil[convdb.ConversationRequestOutputID]()); err != nil {
			return err
		}
		_, err = tracedb.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &tracedb.TraceRequestCreateParams{
			TraceID:               traced.ID,
			ConversationRequestID: conversation.RequestID("again"),
		})
		return err
	})

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil), 24*time.Hour, 24*time.Hour).RunOnce(ctx)

	inTx(t, db, func(ctx context.Context) error {
		for name, c := range map[string]*convdb.Conversation{"requested": requested, "answered": answered} {
			if _, err := convdb.NewConversationQueries(db).GetConversation(ctx, c.ID); err != nil {
				t.Errorf("%s conversation: %v", name, err)
			}
		}
		if _, err := tracedb.NewTraceQueries(db).FindTraceByID(ctx, traced.ID); err != nil {
			t.Errorf("traced trace: %v", err)
		}
		return nil
	})
}

// With no retention set, nothing is deleted.
func TestWorkerKeepsEverythingWithoutRetention(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()

	idle := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	trace := createTrace(t, db, idle, "snapshot", twoDaysAgo)

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil), 0, 0).RunOnce(ctx)

	inTx(t, db, func(ctx context.Context) error {
		if _, err := convdb.NewConversationQueries(db).GetConversation(ctx, idle.ID); err != nil {
			t.Errorf("conversation: %v", err)
		}
		if _, err := tracedb.NewTraceQueries(db).FindTraceByID(ctx, trace.ID); err != nil {
			t.Errorf("trace: %v", err)
		}
		return nil
	})
}

// cancelHook counts the requests it hears were cancelled.
type cancelHook struct{ cancelled []conversation.RequestID }

func (h *cancelHook) OnRequestCancelled(_ context.Context, _ conversation.Conversation, requestID conversation.RequestID) error {
	h.cancelled = append(h.cancelled, requestID)
	return nil
}

// An idle conversation with a request still active, such as one waiting on a
// task, is deleted with the request ending as a cancelled request does, so
// what the request used is reported.
func TestAnIdleConversationsActiveRequestIsCancelledBeforeItIsDeleted(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()
	idle := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	var waiting *convdb.ConversationRequest
	inTx(t, db, func(ctx context.Context) error {
		var err error
		waiting, err = convdb.NewConversationRequestQueries(db).CreateConversationRequest(ctx, &convdb.ConversationRequestCreateParams{
			ConversationID: idle.ID,
			Request:        serializable.VString("waiting on a task"),
			Status:         convdb.ConversationRequestStatusActive,
		})
		if err != nil {
			return err
		}
		_, err = db.Exec(ctx, "UPDATE conversation SET last_activity_at = ? WHERE id = ?", twoDaysAgo, int64(idle.ID))
		return err
	})

	hook := &cancelHook{}
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, convruntime.WithEventHooks(hook)), 24*time.Hour, 0).RunOnce(ctx)

	if len(hook.cancelled) != 1 || hook.cancelled[0] != conversation.RequestID(waiting.ID.ExternalRepresentation()) {
		t.Errorf("cancelled %v, want only the active request %s", hook.cancelled, waiting.ID.ExternalRepresentation())
	}
	inTx(t, db, func(ctx context.Context) error {
		if _, err := convdb.NewConversationQueries(db).GetConversation(ctx, idle.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("the conversation: err = %v, want it deleted", err)
		}
		return nil
	})
}

func setup(t *testing.T) (*tx.DB, filestore.Backend, string) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/retention.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("conversation migrate: %v", err)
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

	fsRoot := t.TempDir()
	fsBackend, err := disk.New(fsRoot)
	if err != nil {
		t.Fatalf("filestore: %v", err)
	}
	t.Cleanup(func() { fsBackend.Close() })

	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))), fsBackend, fsRoot
}

func inTx(t *testing.T, db *tx.DB, fn func(ctx context.Context) error) {
	t.Helper()
	if _, err := tx.DoTx(context.Background(), db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	}); err != nil {
		t.Fatal(err)
	}
}

// createConversation makes a conversation started at startedAt, with one
// request and one output added at lastActivityAt.
func createConversation(t *testing.T, db *tx.DB, startedAt time.Time, lastActivityAt time.Time) *convdb.Conversation {
	t.Helper()
	var created *convdb.Conversation
	inTx(t, db, func(ctx context.Context) error {
		var err error
		created, err = convdb.NewConversationQueries(db).CreateConversation(ctx, &convdb.ConversationCreateParams{
			MeshID:        "mesh",
			MeshVersionID: "version",
		})
		if err != nil {
			return err
		}
		request, err := convdb.NewConversationRequestQueries(db).CreateConversationRequest(ctx, &convdb.ConversationRequestCreateParams{
			ConversationID: created.ID,
			Request:        serializable.VString("hello"),
			Status:         convdb.ConversationRequestComplete,
		})
		if err != nil {
			return err
		}
		output, err := convdb.NewConversationRequestOutputQueries(db).CreateConversationRequestOutput(ctx, created.ID, request.ID,
			conversation.RequestOutputTypeResponse, serializable.VString("hi"), nil, optional.Nil[convdb.ConversationRequestOutputID]())
		if err != nil {
			return err
		}
		// The request and output set last_activity_at to now, so it is set
		// back too.
		if _, err := db.Exec(ctx, "UPDATE conversation SET created_at = ?, last_activity_at = ? WHERE id = ?", startedAt, lastActivityAt, int64(created.ID)); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "UPDATE conversation_request SET created_at = ? WHERE id = ?", lastActivityAt, int64(request.ID)); err != nil {
			return err
		}
		_, err = db.Exec(ctx, "UPDATE conversation_request_output SET created_at = ? WHERE id = ?", lastActivityAt, int64(output.ID))
		return err
	})
	return created
}

// createTrace makes a trace of c on a snapshot of its own, with one request
// added at lastActivityAt. The trace was started two days ago.
func createTrace(t *testing.T, db *tx.DB, c *convdb.Conversation, snapshotHash string, lastActivityAt time.Time) *tracedb.Trace {
	t.Helper()
	var created *tracedb.Trace
	inTx(t, db, func(ctx context.Context) error {
		snapshot, err := tracedb.NewTraceSnapshotQueries(db).CreateSnapshot(ctx, &tracedb.TraceSnapshotCreateParams{
			Name:          "mesh",
			MeshID:        configuration.MeshID(1),
			MeshVersionID: configuration.MeshVersionID(1),
			MeshConfig:    []byte("{}"),
			Hash:          snapshotHash,
		})
		if err != nil {
			return err
		}
		created, err = tracedb.NewTraceQueries(db).CreateTrace(ctx, &tracedb.TraceCreateParams{
			ConversationID: c.ID.ExternalRepresentation(),
			SnapshotID:     snapshot.ID,
		})
		if err != nil {
			return err
		}
		request, err := tracedb.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &tracedb.TraceRequestCreateParams{
			TraceID:               created.ID,
			ConversationRequestID: conversation.RequestID("request"),
		})
		if err != nil {
			return err
		}
		// The request set last_activity_at to now, so it is set back too.
		if _, err := db.Exec(ctx, "UPDATE trace SET created_at = ?, last_activity_at = ? WHERE id = ?", twoDaysAgo, lastActivityAt, int64(created.ID)); err != nil {
			return err
		}
		_, err = db.Exec(ctx, "UPDATE trace_request SET created_at = ? WHERE id = ?", lastActivityAt, int64(request.ID))
		return err
	})
	return created
}

func kvNamespace(c *convdb.Conversation) string {
	return "ws-c/" + c.ID.ExternalRepresentation() + "/1"
}

// addWorkspaceData gives c a key and a folder in workspace 1.
func addWorkspaceData(t *testing.T, db *tx.DB, fsBackend filestore.Backend, c *convdb.Conversation) {
	t.Helper()
	inTx(t, db, func(ctx context.Context) error {
		return convdb.NewWorkspaceKVQueries(db).Upsert(ctx, kvNamespace(c), "k", "v", "1", optional.Of(c.ID.ExternalRepresentation()))
	})
	ns := append(workspace.ConversationFilesNamespace(c.ID.ExternalRepresentation()), "1")
	if _, err := fsBackend.Open(context.Background(), ns); err != nil {
		t.Fatal(err)
	}
}

// createAsset stores an asset at storedAt, with a file in each of conversations
// that names it.
func createAsset(t *testing.T, db *tx.DB, storedAt time.Time, conversations ...*convdb.Conversation) convdb.AssetID {
	t.Helper()
	var id convdb.AssetID
	inTx(t, db, func(ctx context.Context) error {
		assets := convdb.NewAssetQueries(db)
		created, err := assets.CreateAsset(ctx, &convdb.AssetCreateParams{ContentType: "image/png", Size: 1, Data: []byte{0}})
		if err != nil {
			return err
		}
		id = created.ID
		for _, c := range conversations {
			if _, err := convdb.NewConversationResourceQueries(db).CreateConversationResource(ctx, &convdb.ConversationResourceCreateParams{
				ConversationID: c.ID,
				Handle:         fmt.Sprintf("r%d", id),
				Kind:           "file",
				AssetID:        optional.Of(id),
			}); err != nil {
				return err
			}
		}
		_, err = db.Exec(ctx, "UPDATE conversation_asset SET created_at = ? WHERE id = ?", storedAt, int64(id))
		return err
	})
	return id
}
