package migrations

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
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

	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	if _, err := provider.UpTo(t.Context(), 20261005000001); err != nil {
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

	if _, err := provider.Up(t.Context()); err != nil {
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

// A resource held in an asset becomes a file that names its asset. A server
// resource becomes a link, with no asset.
func TestFillResourceAssets(t *testing.T) {
	dsn := "file:" + url.PathEscape(filepath.Join(t.TempDir(), "test.db")) + "?_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	// 20261030000002 is the last migration before the resource kinds.
	if _, err := provider.UpTo(t.Context(), 20261030000002); err != nil {
		t.Fatalf("migrate up to the resource kinds: %v", err)
	}
	assetURI := (&url.URL{Scheme: "asset", Host: convdb.AssetID(1).ExternalRepresentation()}).String()
	for _, stmt := range []string{
		`INSERT INTO conversation (mesh_id, mesh_version_id, created_at, updated_at) VALUES ('1', '10', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, created_at) VALUES (1, 1, 'a.png', 1, x'00', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'asset', '` + assetURI + `', '', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, source, uri, name, description, mime_type, created_at) VALUES (1, 'r2', 'mcp://server', 'file:///x', '', '', '', '2026-01-01')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("apply the migration: %v", err)
	}

	rows, err := db.Query(`SELECT handle, kind, asset_id FROM conversation_resource ORDER BY handle`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct {
		handle, kind string
		assetID      sql.NullInt64
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.handle, &r.kind, &r.assetID); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	want := []row{
		{"r1", "file", sql.NullInt64{Int64: 1, Valid: true}},
		{"r2", "link", sql.NullInt64{}},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("resources = %v, want %v", got, want)
	}
}
