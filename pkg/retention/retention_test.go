package retention_test

import (
	"bytes"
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

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/common"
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

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 24*time.Hour, 0).RunOnce(ctx)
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

// One pass of the cleanup removes the workspace data of every deleted
// conversation, however many batches they take.
func TestOneCleanupPassRemovesEveryDeletedConversation(t *testing.T) {
	db, fsBackend, _ := setup(t)
	ctx := context.Background()
	for range 40 {
		addWorkspaceData(t, db, fsBackend, createConversation(t, db, twoDaysAgo, twoDaysAgo))
	}
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 24*time.Hour, 0).RunOnce(ctx)
	if got := pendingDeletes(t, db); len(got) != 40 {
		t.Fatalf("%d conversations waiting for cleanup, want 40", len(got))
	}

	retention.NewConversationCleanup(db, fsBackend).RunOnce(ctx)
	if got := pendingDeletes(t, db); len(got) != 0 {
		t.Errorf("%d conversations still waiting for cleanup", len(got))
	}
}

// A pass ends though the workspace data of every conversation fails to be
// removed: each failure is recorded and tried again later.
func TestACleanupPassEndsWhenRemovalsFail(t *testing.T) {
	db, fsBackend, _ := setup(t)
	ctx := context.Background()
	for range 20 {
		addWorkspaceData(t, db, fsBackend, createConversation(t, db, twoDaysAgo, twoDaysAgo))
	}
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 24*time.Hour, 0).RunOnce(ctx)

	retention.NewConversationCleanup(db, refusingFiles{fsBackend}).RunOnce(ctx)
	got := pendingDeletes(t, db)
	if len(got) != 20 {
		t.Fatalf("%d conversations waiting for cleanup, want 20", len(got))
	}
	for _, row := range got {
		if row.Attempts != 1 {
			t.Errorf("conversation %v was tried %d times, want once", row.ConversationID, row.Attempts)
		}
	}
}

// refusingFiles fails to remove any files.
type refusingFiles struct {
	filestore.Backend
}

func (refusingFiles) RemoveNamespace(context.Context, filestore.Namespace) error {
	return errors.New("the file store is down")
}

// pendingDeletes returns the deleted conversations whose workspace data is
// still to be removed.
func pendingDeletes(t *testing.T, db *tx.DB) []*convdb.ConversationPendingDelete {
	t.Helper()
	var rows []*convdb.ConversationPendingDelete
	inTx(t, db, func(ctx context.Context) error {
		var err error
		rows, err = convdb.NewConversationPendingDeleteQueries(db).ClaimConversationPendingDeletes(ctx, time.Now().Add(time.Hour), 100, 100)
		return err
	})
	return rows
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

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 0, 24*time.Hour).RunOnce(ctx)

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

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 24*time.Hour, 0).RunOnce(ctx)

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

// The content of an asset kept in the blob store is deleted by the blob
// cleanup once the asset is deleted, which it is once no resource names it,
// however recently it was stored. One no resource has named yet keeps its
// content for a day, and so does one a live conversation's resource names.
func TestTheContentOfUnlinkedAssetsIsDeleted(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()
	blobs, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	store := convruntime.NewAssetStore(db, blobs, 0)

	idle := createConversation(t, db, twoDaysAgo, twoDaysAgo)
	active := createConversation(t, db, twoDaysAgo, time.Now())
	recentOfIdle := createBlobAsset(t, db, store, time.Now(), idle)
	ofActive := createBlobAsset(t, db, store, twoDaysAgo, active)
	recentNeverLinked := createBlobAsset(t, db, store, time.Now())

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, store), 24*time.Hour, 0).RunOnce(ctx)
	retention.NewBlobCleanup(db, convdb.NewBlobQueries(db), blobs).RunOnce(ctx)

	for _, c := range []struct {
		name string
		key  string
		kept bool
	}{
		{"recent asset of the idle conversation", recentOfIdle, false},
		{"asset of the active conversation", ofActive, true},
		{"recent asset no resource named", recentNeverLinked, true},
	} {
		rc, err := blobs.OpenBlob(ctx, c.key)
		if err == nil {
			rc.Close()
		}
		if kept := err == nil; kept != c.kept {
			t.Errorf("%s: content kept = %v, want %v (err = %v)", c.name, kept, c.kept, err)
		}
	}
	if left := count(t, db, "SELECT COUNT(*) FROM conversation_asset"); left != 2 {
		t.Errorf("%d assets are left, want 2", left)
	}
}

// refusingBlobs is a blob store that won't delete the refused keys, or any
// key while it is down. It counts the calls to delete blobs.
type refusingBlobs struct {
	blob.Backend
	refused     map[string]bool
	down        bool
	deleteCalls int
}

func (b *refusingBlobs) DeleteBlobs(ctx context.Context, keys []string) ([]string, error) {
	b.deleteCalls++
	if b.down {
		return keys, errors.New("the blob store is down")
	}
	var deletable, refused []string
	for _, key := range keys {
		if b.refused[key] {
			refused = append(refused, key)
		} else {
			deletable = append(deletable, key)
		}
	}
	if failed, err := b.Backend.DeleteBlobs(ctx, deletable); err != nil {
		return append(failed, refused...), err
	}
	if len(refused) > 0 {
		return refused, errors.New("refused")
	}
	return nil, nil
}

// Content that isn't deleted stays queued, to be tried again a while later,
// while the rest is deleted. Content already gone counts as deleted.
func TestContentThatIsntDeletedIsTriedAgain(t *testing.T) {
	db, _, _ := setup(t)
	ctx := context.Background()
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	blobs := &refusingBlobs{Backend: files, refused: map[string]bool{}}
	store := convruntime.NewAssetStore(db, blobs, 0)
	cleanup := retention.NewBlobCleanup(db, convdb.NewBlobQueries(db), blobs)

	first, refused, last := createBlobAsset(t, db, store, twoDaysAgo), createBlobAsset(t, db, store, twoDaysAgo), createBlobAsset(t, db, store, twoDaysAgo)
	alreadyGone := createBlobAsset(t, db, store, twoDaysAgo)
	if _, err := files.DeleteBlobs(ctx, []string{alreadyGone}); err != nil {
		t.Fatal(err)
	}
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, store), 0, 0).RunOnce(ctx)
	queued := func() int {
		t.Helper()
		return count(t, db, "SELECT COUNT(*) FROM conversation_blob_pending_delete")
	}
	// A failed delete waits before it is tried again; this one has waited.
	waited := func() {
		t.Helper()
		inTx(t, db, func(ctx context.Context) error {
			_, err := db.Exec(ctx, "UPDATE conversation_blob_pending_delete SET last_attempt_at = ?", twoDaysAgo)
			return err
		})
	}

	blobs.down = true
	cleanup.RunOnce(ctx)
	if got := queued(); got != 4 {
		t.Errorf("with the blob store down, %d keys are queued, want all 4", got)
	}
	cleanup.RunOnce(ctx)
	if blobs.deleteCalls != 1 {
		t.Errorf("content that just failed was tried again at once: %d calls", blobs.deleteCalls)
	}

	waited()
	blobs.down = false
	blobs.refused[refused] = true
	cleanup.RunOnce(ctx)
	if got := queued(); got != 1 {
		t.Errorf("with one key refused, %d keys are queued, want 1", got)
	}
	for _, c := range []struct {
		key  string
		kept bool
	}{{first, false}, {refused, true}, {last, false}} {
		rc, err := files.OpenBlob(ctx, c.key)
		if err == nil {
			rc.Close()
		}
		if kept := err == nil; kept != c.kept {
			t.Errorf("content %s kept = %v, want %v", c.key, kept, c.kept)
		}
	}

	waited()
	delete(blobs.refused, refused)
	cleanup.RunOnce(ctx)
	if got := queued(); got != 0 {
		t.Errorf("once the content is deleted, %d keys are queued, want none", got)
	}
}

// A pass whose content isn't deleted stops, though more is queued, rather
// than asking a blob store that is down again at once.
func TestACleanupPassStopsWhenContentIsntDeleted(t *testing.T) {
	db, _, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	blobs := &refusingBlobs{Backend: files, down: true}
	store := convruntime.NewAssetStore(db, blobs, 0)
	for range 101 {
		createBlobAsset(t, db, store, twoDaysAgo)
	}
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, store), 0, 0).RunOnce(ctx)

	retention.NewBlobCleanup(db, convdb.NewBlobQueries(db), blobs).RunOnce(ctx)
	if blobs.deleteCalls != 1 {
		t.Errorf("the pass tried to delete content %d times, want once", blobs.deleteCalls)
	}
}

// count runs a query that counts rows.
func count(t *testing.T, db *tx.DB, query string) int {
	t.Helper()
	var n int
	inTx(t, db, func(ctx context.Context) error {
		for row, err := range db.Query(ctx, query) {
			if err != nil {
				return err
			}
			if err := row.Scan(&n); err != nil {
				return err
			}
		}
		return nil
	})
	return n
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

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 24*time.Hour, 24*time.Hour).RunOnce(ctx)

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

	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil), 0, 0).RunOnce(ctx)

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
	retention.NewWorker(db, convruntime.NewConversationStore(db, nil, nil, convruntime.WithEventHooks(hook)), 24*time.Hour, 0).RunOnce(ctx)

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

// createBlobAsset stores an asset with its content in the blob store as if at
// storedAt, with a file in each of conversations that names it, and returns
// the key of its content.
func createBlobAsset(t *testing.T, db *tx.DB, store *convruntime.AssetStore, storedAt time.Time, conversations ...*convdb.Conversation) string {
	t.Helper()
	var key string
	inTx(t, db, func(ctx context.Context) error {
		stored, err := store.StoreAsset(ctx, &asset.AssetInfo{ContentType: "image/png", Size: 1, Body: bytes.NewReader([]byte{0})})
		if err != nil {
			return err
		}
		id, err := common.ParseID[convdb.Asset](stored.ID())
		if err != nil {
			return err
		}
		for row, err := range db.Query(ctx, "SELECT conversation_blob.blob_key FROM conversation_asset JOIN conversation_blob ON conversation_blob.id = conversation_asset.blob_id WHERE conversation_asset.id = ?", int64(id)) {
			if err != nil {
				return err
			}
			if err := row.Scan(&key); err != nil {
				return err
			}
		}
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
		_, err = db.Exec(ctx, "UPDATE conversation_asset_unlinked SET reclaim_at = ? WHERE asset_id = ?", storedAt.Add(24*time.Hour), int64(id))
		return err
	})
	return key
}

// createAsset stores an asset as if at storedAt, with a file in each of
// conversations that names it.
func createAsset(t *testing.T, db *tx.DB, storedAt time.Time, conversations ...*convdb.Conversation) convdb.AssetID {
	t.Helper()
	var id convdb.AssetID
	inTx(t, db, func(ctx context.Context) error {
		content, err := convdb.NewBlobQueries(db).CreateBlob(ctx, 1, optional.Of([]byte{0}), optional.Uninitialized[string]())
		if err != nil {
			return err
		}
		created, err := convdb.NewAssetQueries(db).CreateAsset(ctx, &convdb.AssetCreateParams{ContentType: "image/png", BlobID: content})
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
		_, err = db.Exec(ctx, "UPDATE conversation_asset_unlinked SET reclaim_at = ? WHERE asset_id = ?", storedAt.Add(24*time.Hour), int64(id))
		return err
	})
	return id
}
