package cleanup_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/cleanup"
	"github.com/partite-ai/modelg"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

// TestWorker_DrainsKVAndFS exercises the happy path: a deleted
// workspace's KV namespace and on-disk subtree are removed by the
// worker after a single tick, and the pending-delete row is deleted.
func TestWorker_DrainsKVAndFS(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend, fsRoot := setup(t)

	dsQueries := configuration.NewWorkspaceQueries(txDB)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	pendingQueries := configuration.NewWorkspacePendingDeleteQueries(txDB)
	reg := workspace.NewRegistry(dsQueries, kvq, fsBackend)

	var ds *workspace.Workspace
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		row, err := dsQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "to-drain",
			Scope: configuration.WorkspaceScopeGlobal,
		})
		if err != nil {
			return struct{}{}, err
		}
		ds, err = reg.Load(ctx, row.ID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	access := workspace.AccessContext{}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		kvStore, err := ds.KV(access)
		if err != nil {
			return struct{}{}, err
		}
		if err := kvStore.Set(ctx, "k1", "v1"); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, kvStore.Set(ctx, "k2", "v2")
	}); err != nil {
		t.Fatalf("kv seed: %v", err)
	}

	// Open the fs root so the worker has something to remove.
	if _, err := ds.FS(t.Context(), access); err != nil {
		t.Fatalf("fs open: %v", err)
	}
	// Sanity: the per-store dir exists on disk.
	storeDir := filepath.Join(fsRoot, "workspaces", strconv.FormatInt(int64(ds.ID), 10))
	if _, err := os.Stat(storeDir); err != nil {
		t.Fatalf("store dir missing pre-drain: %v", err)
	}

	// Deleting the workspace queues it, by a trigger.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, dsQueries.DeleteWorkspace(ctx, ds.ID)
	}); err != nil {
		t.Fatalf("enqueue+delete: %v", err)
	}
	if n := countPending(t, ctx, txDB, pendingQueries); n != 1 {
		t.Fatalf("pre-drain pending count: got %d, want 1", n)
	}

	worker := cleanup.NewWorker(txDB, pendingQueries, kvq, fsBackend, cleanup.Config{})
	worker.RunOnce(ctx)

	if n := countPending(t, ctx, txDB, pendingQueries); n != 0 {
		t.Fatalf("post-drain pending count: got %d, want 0", n)
	}

	// KV rows for the namespace are deleted.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		keys, err := kvq.ListWithPrefix(ctx, namespaceFor(ds.ID, configuration.WorkspaceScopeGlobal), "")
		if err != nil {
			return struct{}{}, err
		}
		if len(keys) != 0 {
			t.Fatalf("post-drain kv keys: got %d, want 0 (%v)", len(keys), keys)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("kv check: %v", err)
	}

	// FS subtree is deleted.
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("store dir still present after drain (err=%v)", err)
	}
}

// TestWorker_LeavesConversationScopedKV checks that deleting a
// conversation-scoped workspace leaves its KV rows in each conversation:
// they are deleted after the conversation is, since it may still refer to them.
func TestWorker_LeavesConversationScopedKV(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend, _ := setup(t)

	dsQueries := configuration.NewWorkspaceQueries(txDB)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	pendingQueries := configuration.NewWorkspacePendingDeleteQueries(txDB)
	reg := workspace.NewRegistry(dsQueries, kvq, fsBackend)

	var deleted, kept *workspace.Workspace
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, name := range []string{"to-drain", "to-keep"} {
			row, err := dsQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
				Name:  name,
				Scope: configuration.WorkspaceScopeConversation,
			})
			if err != nil {
				return struct{}{}, err
			}
			ds, err := reg.Load(ctx, row.ID)
			if err != nil {
				return struct{}{}, err
			}
			if deleted == nil {
				deleted = ds
			} else {
				kept = ds
			}
		}
		for _, ds := range []*workspace.Workspace{deleted, kept} {
			for _, conv := range []string{"rcnv_a", "rcnv_b"} {
				kvStore, err := ds.KV(workspace.AccessContext{ConversationID: conv})
				if err != nil {
					return struct{}{}, err
				}
				if err := kvStore.Set(ctx, "k", "v"); err != nil {
					return struct{}{}, err
				}
			}
		}
		return struct{}{}, dsQueries.DeleteWorkspace(ctx, deleted.ID)
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	cleanup.NewWorker(txDB, pendingQueries, kvq, fsBackend, cleanup.Config{}).RunOnce(ctx)

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, conv := range []string{"rcnv_a", "rcnv_b"} {
			for _, ds := range []*workspace.Workspace{deleted, kept} {
				kvStore, err := ds.KV(workspace.AccessContext{ConversationID: conv})
				if err != nil {
					return struct{}{}, err
				}
				_, found, err := kvStore.Get(ctx, "k")
				if err != nil {
					return struct{}{}, err
				}
				if !found {
					t.Errorf("workspace %s in %s: its value is gone, want it kept for the conversation", ds.Name, conv)
				}
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("kv check: %v", err)
	}
}

// TestWorker_FailureBumpsAttempts wraps the KV drainer with a failing
// implementation: when DeleteWorkspaceKVByNamespacePrefix errors, the
// worker should leave the pending row in place and bump
// attempts + last_error.
func TestWorker_FailureBumpsAttempts(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend, _ := setup(t)

	dsQueries := configuration.NewWorkspaceQueries(txDB)
	pendingQueries := configuration.NewWorkspacePendingDeleteQueries(txDB)

	var dsID configuration.WorkspaceID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		row, err := dsQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "to-fail",
			Scope: configuration.WorkspaceScopeGlobal,
		})
		if err != nil {
			return struct{}{}, err
		}
		dsID = row.ID
		return struct{}{}, dsQueries.DeleteWorkspace(ctx, dsID)
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	failingKV := failingDrainer{err: errors.New("induced kv drain failure")}
	worker := cleanup.NewWorker(txDB, pendingQueries, failingKV, fsBackend, cleanup.Config{
		// 0 means "every row is eligible regardless of last_attempt_at".
		RetryAfter: 0,
	})
	// One ms so the row's enqueued_at is strictly in the past.
	time.Sleep(time.Millisecond)
	worker.RunOnce(ctx)

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		rows, err := pendingQueries.ClaimWorkspacePendingDeletes(ctx, time.Now().Add(time.Hour), anyAttempts, 10)
		if err != nil {
			return struct{}{}, err
		}
		if len(rows) != 1 {
			t.Fatalf("post-failure rows: got %d, want 1", len(rows))
		}
		row := rows[0]
		if row.Attempts < 1 {
			t.Errorf("attempts: got %d, want >= 1", row.Attempts)
		}
		if !row.LastError.IsSet() || row.LastError.Value() == "" {
			t.Errorf("last_error: empty, want non-empty (got %+v)", row.LastError)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("post-check: %v", err)
	}
}

// Rows that have reached MaxAttempts are not claimed again, so a full batch of
// them doesn't keep later deleted workspaces from being cleaned up.
func TestWorker_StuckRowsDoNotHoldUpLaterOnes(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend, _ := setup(t)

	dsQueries := configuration.NewWorkspaceQueries(txDB)
	pendingQueries := configuration.NewWorkspacePendingDeleteQueries(txDB)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	deleteWorkspace := func(name string) {
		t.Helper()
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			row, err := dsQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: name, Scope: configuration.WorkspaceScopeGlobal})
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, dsQueries.DeleteWorkspace(ctx, row.ID)
		}); err != nil {
			t.Fatalf("delete workspace %s: %v", name, err)
		}
	}
	config := cleanup.Config{BatchSize: 2, MaxAttempts: 1, RetryAfter: time.Nanosecond}

	// Two rows, a whole batch, fail their one attempt and are stuck.
	deleteWorkspace("stuck-1")
	deleteWorkspace("stuck-2")
	cleanup.NewWorker(txDB, pendingQueries, failingDrainer{err: errors.New("induced kv drain failure")}, fsBackend, config).RunOnce(ctx)

	deleteWorkspace("later")
	cleanup.NewWorker(txDB, pendingQueries, kvq, fsBackend, config).RunOnce(ctx)

	if n := countPending(t, ctx, txDB, pendingQueries); n != 2 {
		t.Errorf("%d pending deletes left, want the 2 stuck ones: the later workspace wasn't cleaned up", n)
	}
}

// --- helpers ---------------------------------------------------------------

// anyAttempts claims a pending delete however many times it was attempted.
const anyAttempts = 1 << 30

func setup(t *testing.T) (*tx.DB, filestore.Backend, string) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/cleanup.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("conf migrate: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("conv migrate: %v", err)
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

	fsRoot := t.TempDir()
	fsBackend, err := disk.New(fsRoot)
	if err != nil {
		t.Fatalf("filestore: %v", err)
	}
	t.Cleanup(func() { fsBackend.Close() })

	return txDB, fsBackend, fsRoot
}

func countPending(t *testing.T, ctx context.Context, txDB *tx.DB, q configuration.WorkspacePendingDeleteQueries) int {
	t.Helper()
	var n int
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		rows, err := q.ClaimWorkspacePendingDeletes(ctx, time.Now().Add(time.Hour), anyAttempts, 100)
		if err != nil {
			return struct{}{}, err
		}
		n = len(rows)
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("count pending: %v", err)
	}
	return n
}

// namespaceFor mirrors the package-private namespace formula on
// workspace.Workspace. Hardcoded here so this test breaks if the
// formula changes — the signal to update the worker target too.
func namespaceFor(id configuration.WorkspaceID, scope configuration.WorkspaceScope) string {
	switch scope {
	case configuration.WorkspaceScopeGlobal:
		return "ws-g/" + strconv.FormatInt(int64(id), 10)
	default:
		return "ws-c/" + strconv.FormatInt(int64(id), 10)
	}
}

// Quiet the unused-import linter when fs is only referenced behind a
// build flag in CI; keep the import handy for future test additions
// that walk the backend's fs.FS view directly.
var _ = fs.ValidPath

type failingDrainer struct{ err error }

func (d failingDrainer) DeleteGlobalByWorkspaceID(ctx context.Context, workspaceID string) error {
	return d.err
}
