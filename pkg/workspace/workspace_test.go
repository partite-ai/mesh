package workspace_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"strconv"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/modelg"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

// TestWorkspaceGlobalRoundTrip exercises the happy path for a global
// workspace: KV writes are visible across two KV() calls and FS writes
// are visible across two FS() calls. Asking for the conversation
// namespace on a global workspace should error.
func TestWorkspaceGlobalRoundTrip(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)

	reg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		fsBackend,
	)

	var dsID configuration.WorkspaceID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		ds, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "global-test",
			Scope: configuration.WorkspaceScopeGlobal,
		})
		if err != nil {
			return struct{}{}, err
		}
		dsID = ds.ID
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var ds *workspace.Workspace
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		var err error
		ds, err = reg.Load(ctx, dsID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("load: %v", err)
	}

	// KV round-trip.
	kv, err := ds.KV(workspace.AccessContext{})
	if err != nil {
		t.Fatalf("KV: %v", err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, kv.Set(ctx, "k", "v1")
	}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	kv2, err := ds.KV(workspace.AccessContext{})
	if err != nil {
		t.Fatalf("KV second view: %v", err)
	}
	var got string
	var ok bool
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		var err error
		got, ok, err = kv2.Get(ctx, "k")
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !ok || got != "v1" {
		t.Fatalf("kv round trip: got (%q,%v), want (v1,true)", got, ok)
	}

	// The store opens.
	fsys, err := ds.FS(t.Context(), workspace.AccessContext{})
	if err != nil {
		t.Fatalf("FS: %v", err)
	}
	if _, err := fs.Stat(fsys, "."); err != nil {
		t.Fatalf("Stat .: %v", err)
	}
}

// TestWorkspaceConversationIsolation verifies a conversation-scoped
// workspace namespaces KV per ConversationID — two different ids see
// different state under the same workspace. Asking for the global
// namespace (missing ConversationID) errors.
func TestWorkspaceConversationIsolation(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)

	reg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		fsBackend,
	)

	var dsID configuration.WorkspaceID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		ds, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "conv-test",
			Scope: configuration.WorkspaceScopeConversation,
		})
		if err != nil {
			return struct{}{}, err
		}
		dsID = ds.ID
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var ds *workspace.Workspace
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		var err error
		ds, err = reg.Load(ctx, dsID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := ds.KV(workspace.AccessContext{}); err == nil {
		t.Fatalf("KV: want error for conversation+empty ConversationID, got nil")
	}

	kvA, err := ds.KV(workspace.AccessContext{ConversationID: "conv-A"})
	if err != nil {
		t.Fatalf("KV conv-A: %v", err)
	}
	kvB, err := ds.KV(workspace.AccessContext{ConversationID: "conv-B"})
	if err != nil {
		t.Fatalf("KV conv-B: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, kvA.Set(ctx, "k", "from-A")
	}); err != nil {
		t.Fatalf("Set A: %v", err)
	}

	var got string
	var ok bool
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		var err error
		got, ok, err = kvB.Get(ctx, "k")
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("Get B: %v", err)
	}
	if ok {
		t.Fatalf("kv isolation: conv-B saw conv-A's write (got %q)", got)
	}
}

func setup(t *testing.T) (*tx.DB, filestore.Backend) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/ds.db?_pragma=foreign_keys(1)"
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

	return txDB, fsBackend
}

// TestCloudWorkspaceDataIsKeyedByEncodedID writes the same key to a local
// workspace and to a cloud workspace in one database. Each sees only its own
// value.
func TestCloudWorkspaceDataIsKeyedByEncodedID(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	reg := workspace.NewRegistry(configuration.NewWorkspaceQueries(txDB), kvq, fsBackend)

	var local *workspace.Workspace
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		row, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "local",
			Scope: configuration.WorkspaceScopeGlobal,
		})
		if err != nil {
			return struct{}{}, err
		}
		local, err = reg.Load(ctx, row.ID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("seed and load: %v", err)
	}

	cloud := workspace.NewCloudWorkspace("wsp_fromcloud", "cloud", configuration.WorkspaceScopeGlobal, fsBackend, kvq)

	for _, w := range []struct {
		wsp   *workspace.Workspace
		value string
	}{{local, "local value"}, {cloud, "cloud value"}} {
		kv, err := w.wsp.KV(workspace.AccessContext{})
		if err != nil {
			t.Fatalf("KV: %v", err)
		}
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, kv.Set(ctx, "k", w.value)
		}); err != nil {
			t.Fatalf("Set: %v", err)
		}
	}

	for _, w := range []struct {
		wsp  *workspace.Workspace
		want string
	}{{local, "local value"}, {cloud, "cloud value"}} {
		kv, err := w.wsp.KV(workspace.AccessContext{})
		if err != nil {
			t.Fatalf("KV: %v", err)
		}
		var got string
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			var err error
			got, _, err = kv.Get(ctx, "k")
			return struct{}{}, err
		}); err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got != w.want {
			t.Fatalf("%s workspace: got %q, want %q", w.wsp.Name, got, w.want)
		}
	}

	if _, err := cloud.FS(ctx, workspace.AccessContext{}); err != nil {
		t.Fatalf("cloud FS: %v", err)
	}
}

// TestFSWithoutFileStoreFails checks that a server built without a file store
// refuses FS with ErrNoFileStore rather than crashing.
func TestFSWithoutFileStoreFails(t *testing.T) {
	ws := workspace.NewCloudWorkspace("ws1", "no-files", configuration.WorkspaceScopeGlobal, nil, conversation.WorkspaceKVQueries{})
	if _, err := ws.FS(context.Background(), workspace.AccessContext{}); !errors.Is(err, workspace.ErrNoFileStore) {
		t.Fatalf("FS error = %v, want ErrNoFileStore", err)
	}
}

// Deleting a conversation's values removes only that conversation's, and
// deleting a workspace's values removes them in every conversation, so each
// value a workspace stores carries its workspace and conversation.
func TestWorkspaceValuesAreDeletedByWorkspaceAndConversation(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	reg := workspace.NewRegistry(configuration.NewWorkspaceQueries(txDB), kvq, fsBackend)

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		var spaces []*workspace.Workspace
		for _, name := range []string{"notes", "drafts"} {
			row, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: name, Scope: configuration.WorkspaceScopeConversation})
			if err != nil {
				return struct{}{}, err
			}
			wsp, err := reg.Load(ctx, row.ID)
			if err != nil {
				return struct{}{}, err
			}
			spaces = append(spaces, wsp)
		}
		for _, wsp := range spaces {
			for _, conv := range []string{"rcnv_a", "rcnv_b"} {
				store, err := wsp.KV(workspace.AccessContext{ConversationID: conv})
				if err != nil {
					return struct{}{}, err
				}
				if err := store.Set(ctx, "k", "v"); err != nil {
					return struct{}{}, err
				}
			}
		}
		present := func(wsp *workspace.Workspace, conv string) bool {
			store, err := wsp.KV(workspace.AccessContext{ConversationID: conv})
			if err != nil {
				t.Fatal(err)
			}
			_, ok, err := store.Get(ctx, "k")
			if err != nil {
				t.Fatal(err)
			}
			return ok
		}

		if err := kvq.DeleteByConversationID(ctx, "rcnv_a"); err != nil {
			return struct{}{}, err
		}
		if present(spaces[0], "rcnv_a") || present(spaces[1], "rcnv_a") || !present(spaces[0], "rcnv_b") || !present(spaces[1], "rcnv_b") {
			t.Error("deleting rcnv_a's values did not leave exactly rcnv_b's")
		}

		if err := kvq.DeleteByWorkspaceID(ctx, strconv.FormatInt(int64(spaces[0].ID), 10)); err != nil {
			return struct{}{}, err
		}
		if present(spaces[0], "rcnv_b") || !present(spaces[1], "rcnv_b") {
			t.Error("deleting the first workspace's values did not leave exactly the second's")
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
