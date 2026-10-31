package migrations

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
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

// An asset a resource is held in is linked to that resource's conversation.
// An asset no resource names is left unlinked.
func TestLinkAssets(t *testing.T) {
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
	if _, err := provider.UpTo(t.Context(), assetsLinked-1); err != nil {
		t.Fatalf("migrate up to the links: %v", err)
	}
	held := resource.AssetURI(convdb.AssetID(1).ExternalRepresentation())
	for _, stmt := range []string{
		`INSERT INTO conversation (mesh_id, mesh_version_id, created_at, updated_at) VALUES ('1', '10', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, created_at) VALUES (1, 1, 'a.png', 1, x'00', '2026-01-01')`,
		`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, created_at) VALUES (2, 1, '', 1, x'00', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'asset', '` + held + `', '', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, source, uri, name, description, mime_type, created_at) VALUES (1, 'r2', 'mcp://server', 'file:///x', '', '', '', '2026-01-01')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("apply the migration: %v", err)
	}

	rows, err := db.Query(`SELECT conversation_id, asset_id FROM conversation_asset_link`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var links [][2]int64
	for rows.Next() {
		var link [2]int64
		if err := rows.Scan(&link[0], &link[1]); err != nil {
			t.Fatal(err)
		}
		links = append(links, link)
	}
	if len(links) != 1 || links[0] != [2]int64{1, 1} {
		t.Fatalf("links = %v, want only conversation 1 to asset 1", links)
	}
}
