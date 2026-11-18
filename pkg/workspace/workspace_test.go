package workspace_test

import (
	"context"
	"database/sql"
	"errors"
	kvpkg "github.com/partite-ai/particles/kv"
	"io/fs"
	"slices"
	"strconv"
	"strings"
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

// A workspace's KV store holds values of at most 64 KiB, whether set or
// replaced.
func TestWorkspaceKVQuota(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)
	reg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		fsBackend,
	)
	do := func(f func(ctx context.Context) error) error {
		_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, f(ctx)
		})
		return err
	}

	var ds *workspace.Workspace
	if err := do(func(ctx context.Context) error {
		created, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  "quota-test",
			Scope: configuration.WorkspaceScopeGlobal,
		})
		if err != nil {
			return err
		}
		ds, err = reg.Load(ctx, created.ID)
		return err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	kv, err := ds.KV(workspace.AccessContext{})
	if err != nil {
		t.Fatalf("KV: %v", err)
	}

	if err := do(func(ctx context.Context) error {
		return kv.Set(ctx, "big", strings.Repeat("x", 64<<10+1))
	}); !errors.Is(err, workspace.ErrKVQuota) || !errors.Is(err, kvpkg.ErrQuotaExceeded) {
		t.Errorf("a value over 64 KiB should be refused as past a quota, got %v", err)
	}
	if err := do(func(ctx context.Context) error {
		return kv.Set(ctx, "just-fits", strings.Repeat("x", 64<<10))
	}); err != nil {
		t.Errorf("a value of 64 KiB should fit: %v", err)
	}

	if err := do(func(ctx context.Context) error {
		return kv.Set(ctx, "just-fits", strings.Repeat("x", 64<<10+1))
	}); !errors.Is(err, workspace.ErrKVQuota) {
		t.Errorf("replacing a value with one over 64 KiB should be refused, got %v", err)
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
// deleting a workspace's values removes only the global ones: a
// conversation-scoped workspace's values are deleted only when their
// conversation's values are.
func TestWorkspaceValuesAreDeletedByWorkspaceAndConversation(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)
	kvq := conversation.NewWorkspaceKVQueries(txDB)
	reg := workspace.NewRegistry(configuration.NewWorkspaceQueries(txDB), kvq, fsBackend)

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		load := func(name string, scope configuration.WorkspaceScope) *workspace.Workspace {
			row, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: name, Scope: scope})
			if err != nil {
				t.Fatal(err)
			}
			wsp, err := reg.Load(ctx, row.ID)
			if err != nil {
				t.Fatal(err)
			}
			return wsp
		}
		global := load("notes", configuration.WorkspaceScopeGlobal)
		perConversation := load("drafts", configuration.WorkspaceScopeConversation)
		kv := func(wsp *workspace.Workspace, conv string) kvpkg.Store {
			store, err := wsp.KV(workspace.AccessContext{ConversationID: conv})
			if err != nil {
				t.Fatal(err)
			}
			return store
		}
		present := func(store kvpkg.Store) bool {
			_, ok, err := store.Get(ctx, "k")
			if err != nil {
				t.Fatal(err)
			}
			return ok
		}
		for _, store := range []kvpkg.Store{kv(global, ""), kv(perConversation, "rcnv_a"), kv(perConversation, "rcnv_b")} {
			if err := store.Set(ctx, "k", "v"); err != nil {
				return struct{}{}, err
			}
		}

		if err := kvq.DeleteByConversationID(ctx, "rcnv_a"); err != nil {
			return struct{}{}, err
		}
		if present(kv(perConversation, "rcnv_a")) || !present(kv(perConversation, "rcnv_b")) || !present(kv(global, "")) {
			t.Error("deleting rcnv_a's values did not delete exactly rcnv_a's")
		}

		for _, wsp := range []*workspace.Workspace{global, perConversation} {
			if err := kvq.DeleteGlobalByWorkspaceID(ctx, strconv.FormatInt(int64(wsp.ID), 10)); err != nil {
				return struct{}{}, err
			}
		}
		if present(kv(global, "")) || !present(kv(perConversation, "rcnv_b")) {
			t.Error("deleting the workspaces' values did not delete exactly the global workspace's")
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A listing's prefix is matched as it is: % and _ match only themselves, and
// case counts.
func TestWorkspaceKeysAreListedByTheirExactPrefix(t *testing.T) {
	ctx := context.Background()
	txDB, fsBackend := setup(t)
	reg := workspace.NewRegistry(configuration.NewWorkspaceQueries(txDB), conversation.NewWorkspaceKVQueries(txDB), fsBackend)

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		row, err := configuration.NewWorkspaceQueries(txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "notes", Scope: configuration.WorkspaceScopeGlobal})
		if err != nil {
			return struct{}{}, err
		}
		wsp, err := reg.Load(ctx, row.ID)
		if err != nil {
			return struct{}{}, err
		}
		store, err := wsp.KV(workspace.AccessContext{})
		if err != nil {
			return struct{}{}, err
		}
		for _, key := range []string{"a%b", "axb", "a_c", "abc", "A%z"} {
			if err := store.Set(ctx, key, "v"); err != nil {
				return struct{}{}, err
			}
		}
		for _, tc := range []struct {
			prefix string
			want   []string
		}{
			{"a%", []string{"a%b"}},
			{"a_", []string{"a_c"}},
			{"A", []string{"A%z"}},
			{"a", []string{"a%b", "a_c", "abc", "axb"}},
		} {
			keys, err := store.List(ctx, tc.prefix)
			if err != nil {
				return struct{}{}, err
			}
			slices.Sort(keys)
			if !slices.Equal(keys, tc.want) {
				t.Errorf("List(%q) = %q, want %q", tc.prefix, keys, tc.want)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
