package particle

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	filestoredisk "github.com/partite-ai/mesh/pkg/filestore/disk"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/modelg"
	prt "github.com/partite-ai/particles/runtime"
)

type fixedMounts struct{ mounts *InstalledParticleMounts }

func (f fixedMounts) Resolve(context.Context, ID) (*InstalledParticleMounts, error) {
	return f.mounts, nil
}

// trialSetup returns a database with the workspace KV table, a file store in
// a directory of its own, and a workspace of each scope over them.
func trialSetup(t *testing.T) (db *tx.DB, filesDir string, conversationScoped, global *workspace.Workspace) {
	t.Helper()
	pkgsqlite.RegisterStdlibFunctions()
	dbURL := "file:" + t.TempDir() + "/trial.db"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatal(err)
	}
	migrator.Close()
	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection, pkgsqlite.RegisterCustomFunctions)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db = tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))

	filesDir = t.TempDir()
	files, err := filestoredisk.New(filesDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	kvq := conversation.NewWorkspaceKVQueries(db)
	conversationScoped = workspace.NewCloudWorkspace("ws-c", "drafts", configuration.WorkspaceScopeConversation, files, kvq)
	global = workspace.NewCloudWorkspace("ws-g", "notes", configuration.WorkspaceScopeGlobal, files, kvq)
	return db, filesDir, conversationScoped, global
}

func storedValues(t *testing.T, db *tx.DB) int {
	t.Helper()
	count, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (int, error) {
		var n int
		for row, err := range db.Query(ctx, "SELECT COUNT(*) FROM workspace_kv") {
			if err != nil {
				return 0, err
			}
			if err := row.Scan(&n); err != nil {
				return 0, err
			}
		}
		return n, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func storedFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := fs.WalkDir(os.DirFS(dir), ".", func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A trial call's conversation-scoped KV is in memory, so nothing it writes is
// stored. Its global KV is the real one.
func TestATrialCallsConversationKVIsNotStored(t *testing.T) {
	ctx := context.Background()
	manifest := &prt.Manifest{Capabilities: prt.Capabilities{KV: &prt.KVCapability{Enabled: true}}}
	for _, tc := range []struct {
		name   string
		scope  func(conversationScoped, global *workspace.Workspace) *workspace.Workspace
		stored int
	}{
		{"conversation-scoped", func(c, _ *workspace.Workspace) *workspace.Workspace { return c }, 0},
		{"global", func(_, g *workspace.Workspace) *workspace.Workspace { return g }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _, conversationScoped, global := trialSetup(t)
			s := &Service{installedParticleMounts: fixedMounts{&InstalledParticleMounts{KVWorkspace: tc.scope(conversationScoped, global)}}}
			store, _, _, err := s.resolveWorkspace(ctx, "ip-1", manifest, workspace.AccessContext{}, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, store.Set(ctx, "k", "v")
			}); err != nil {
				t.Fatal(err)
			}
			if n := storedValues(t, db); n != tc.stored {
				t.Errorf("%d values were stored, want %d", n, tc.stored)
			}
		})
	}
}

// A trial call's conversation-scoped files are in a directory of their own,
// removed when the call ends. Its global files are the real ones.
func TestATrialCallsConversationFilesAreRemoved(t *testing.T) {
	ctx := context.Background()
	_, filesDir, conversationScoped, global := trialSetup(t)
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	call := &PreparedCall{
		Trial:  true,
		Mounts: map[string]*workspace.Workspace{"drafts": conversationScoped, "notes": global},
	}
	mounts, closeMounts, err := call.openMounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, fsys := range mounts {
		if err := writeFile(fsys, "f.txt"); err != nil {
			t.Fatalf("write to %s: %v", name, err)
		}
	}
	if n := storedFiles(t, tempDir); n != 1 {
		t.Fatalf("%d files are in the trial's directory, want the conversation-scoped one", n)
	}
	closeMounts()

	if n := storedFiles(t, filesDir); n != 1 {
		t.Errorf("%d files are in the real file store, want the global one only", n)
	}
	if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
		t.Errorf("the trial's directory was not removed: %v, %v", entries, err)
	}
}

// writeFile writes a one-byte file at the root of fsys, as a particle does.
func writeFile(fsys fs.FS, name string) error {
	return writeFileOf(fsys, name, 1)
}

// writeFileOf writes a file of size bytes at the root of fsys, as a particle
// does.
func writeFileOf(fsys fs.FS, name string, size int) error {
	root, err := fsys.Open(".")
	if err != nil {
		return err
	}
	defer root.Close()
	dir, ok := root.(interface {
		OpenAt(name string, flag int, perm fs.FileMode) (fs.File, error)
	})
	if !ok {
		return fmt.Errorf("the root of %T cannot open files for writing", fsys)
	}
	f, err := dir.OpenAt(name, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	w, ok := f.(io.Writer)
	if !ok {
		return fmt.Errorf("%T cannot be written", f)
	}
	_, err = w.Write(bytes.Repeat([]byte("x"), size))
	return err
}

// A trial call's temporary workspaces hold a bounded amount, so a trial cannot
// fill the server's memory or disk.
func TestATrialCallsTemporaryWorkspacesAreCapped(t *testing.T) {
	ctx := context.Background()
	_, _, conversationScoped, _ := trialSetup(t)
	t.Setenv("TMPDIR", t.TempDir())
	manifest := &prt.Manifest{Capabilities: prt.Capabilities{KV: &prt.KVCapability{Enabled: true}}}
	s := &Service{installedParticleMounts: fixedMounts{&InstalledParticleMounts{KVWorkspace: conversationScoped}}}

	store, _, _, err := s.resolveWorkspace(ctx, "ip-1", manifest, workspace.AccessContext{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, "k", strings.Repeat("x", TrialKVMaxBytes+1)); err == nil {
		t.Error("a trial stored more KV than its cap")
	}

	call := &PreparedCall{Trial: true, Mounts: map[string]*workspace.Workspace{"drafts": conversationScoped}}
	mounts, closeMounts, err := call.openMounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeMounts()
	if err := writeFileOf(mounts["drafts"], "big", TrialFilesMaxBytes+1); err == nil {
		t.Error("a trial wrote more files than its cap")
	}
}
