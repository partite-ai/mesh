package migrations

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

// Traces map hops to checkpoints by id, so the checkpoints written after the
// immutable checkpoint migration must not reuse the ids of the ones it drops.
func TestImmutableCheckpointsContinueTheOldIDs(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "test.db")
	dsn := "file:" + url.PathEscape(tmp) + "?_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	goose.SetTableName("goose_db_version_conversation")
	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite"); err != nil {
		t.Fatalf("set dialect: %v", err)
	}
	if err := goose.UpTo(db, "sqlite", 20261005000001); err != nil {
		t.Fatalf("migrate up to the old checkpoints: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO conversation (mesh_id, mesh_version_id, created_at, updated_at) VALUES ('1', '10', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_request (conversation_id, request, status, created_at, updated_at) VALUES (1, '{}', 1, '2026-01-01', '2026-01-01')`,
		`INSERT INTO checkpoint (id, conversation_id, node_id, node_state, created_at) VALUES (41, 1, 'agent', '{}', '2026-01-01')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}

	if err := goose.Up(db, "sqlite"); err != nil {
		t.Fatalf("apply the migration: %v", err)
	}

	var id int64
	err = db.QueryRow(`INSERT INTO checkpoint (conversation_id, request_id, node_id, depth, created_at) VALUES (1, 1, 'agent', 0, '2026-01-01') RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatalf("insert a new checkpoint: %v", err)
	}
	if id <= 41 {
		t.Fatalf("new checkpoint id = %d, want one above the old 41", id)
	}
}
