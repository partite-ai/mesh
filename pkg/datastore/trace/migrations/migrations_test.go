package migrations

import (
	"database/sql"
	"io/fs"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	_ "modernc.org/sqlite"
)

// A trace stored before activity was recorded gets the time of the latest
// request added to it, or its own when it has none.
func TestTracesGetTheirLastActivity(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, err := fs.Sub(migrationsFS, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.NewStore(goose.DialectSQLite3, "goose_db_version_trace")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider("", db, files, goose.WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261110000001); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO trace (id, conversation_id, snapshot_id, created_at) VALUES
			(1, 'a', 1, '2026-01-01 00:00:00'),
			(2, 'b', 1, '2026-01-01 00:00:00')`,
		`INSERT INTO trace_request (trace_id, conversation_request_id, created_at) VALUES
			(1, 'r1', '2026-01-15 00:00:00'),
			(1, 'r2', '2026-02-01 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[int]string{1: "2026-02-01T00:00:00Z", 2: "2026-01-01T00:00:00Z"} {
		var got string
		if err := db.QueryRow(`SELECT last_activity_at FROM trace WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("trace %d: last activity %q, want %q", id, got, want)
		}
	}
}
