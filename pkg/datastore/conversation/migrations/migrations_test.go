package migrations

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

// The triggers call NOW(), which the server registers before it migrates.
func TestMain(m *testing.M) {
	pkgsqlite.RegisterStdlibFunctions()
	m.Run()
}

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

// Going back before the resource kinds keeps the links and the files held in
// assets, which the code before them reads, and drops the rest. Files the new
// code wrote have no source or URI, so two of them would break the old unique
// index.
func TestResourceKindsGoBack(t *testing.T) {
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
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	assetURI := (&url.URL{Scheme: "asset", Host: convdb.AssetID(1).ExternalRepresentation()}).String()
	for _, stmt := range []string{
		`INSERT INTO conversation (mesh_id, mesh_version_id, created_at, updated_at) VALUES ('1', '10', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'file', 'asset', '` + assetURI + `', '', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, source, uri, name, description, mime_type, created_at) VALUES (1, 'r2', 'link', 'mcp://server', 'file:///x', '', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, source, uri, name, description, mime_type, created_at) VALUES (1, 'r3', 'file', '', '', 'a.txt', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, source, uri, name, description, mime_type, created_at) VALUES (1, 'r4', 'file', '', '', 'b.txt', '', '', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, source, uri, name, description, mime_type, created_at) VALUES (1, 'r5', 'tool_media', 'mcp://server', '', '', '', '', '2026-01-01')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}

	// 20261030000002 is the last migration before the resource kinds.
	if _, err := provider.DownTo(t.Context(), 20261030000002); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	rows, err := db.Query(`SELECT handle FROM conversation_resource ORDER BY handle`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var handles []string
	for rows.Next() {
		var handle string
		if err := rows.Scan(&handle); err != nil {
			t.Fatal(err)
		}
		handles = append(handles, handle)
	}
	if strings.Join(handles, ",") != "r1,r2" {
		t.Errorf("resources kept = %v, want r1 and r2", handles)
	}
}

// A workspace value stored before rows carried their IDs gets the workspace
// and conversation its namespace names.
func TestWorkspaceKVRowsGetTheirIDs(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261031000001); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspace_kv (namespace, key, value, updated_at)
		VALUES ('ws-g/7', 'k', 'v', '2026-01-01'), ('ws-c/rcnv_abc/8', 'k', 'v', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	for namespace, want := range map[string][2]string{
		"ws-g/7":          {"7", ""},
		"ws-c/rcnv_abc/8": {"8", "rcnv_abc"},
	} {
		var workspaceID string
		var conversationID sql.NullString
		if err := db.QueryRow(`SELECT workspace_id, conversation_id FROM workspace_kv WHERE namespace = ?`, namespace).Scan(&workspaceID, &conversationID); err != nil {
			t.Fatal(err)
		}
		if workspaceID != want[0] || conversationID.String != want[1] {
			t.Errorf("%s: workspace %q, conversation %q; want %q, %q", namespace, workspaceID, conversationID.String, want[0], want[1])
		}
	}
}

// Assets stored before links were tracked are listed as unlinked when no
// resource names them.
func TestAssetsNoResourceNamesAreListedUnlinked(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261110000001); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO conversation (id, mesh_id, mesh_version_id, created_at, updated_at) VALUES (1, '1', '10', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, created_at) VALUES (1, 1, 'a.png', 1, x'00', '2026-01-01'), (2, 1, 'b.png', 1, x'00', '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'file', 1, '', '', '', '', '', '2026-01-01')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}
	if _, err := provider.UpTo(t.Context(), 20261110000002); err != nil {
		t.Fatal(err)
	}

	var unlinked string
	if err := db.QueryRow(`SELECT group_concat(asset_id) FROM conversation_asset_unlinked`).Scan(&unlinked); err != nil {
		t.Fatal(err)
	}
	if unlinked != "2" {
		t.Errorf("unlinked assets = %q, want 2", unlinked)
	}
}

// A conversation stored before activity was recorded gets the time of the
// latest thing added to it: a request, an output of a request, or itself.
func TestConversationsGetTheirLastActivity(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261110000002); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO conversation (id, mesh_id, mesh_version_id, created_at, updated_at) VALUES
			(1, '1', '10', '2026-01-01 00:00:00', '2026-01-01'),
			(2, '1', '10', '2026-01-01 00:00:00', '2026-01-01'),
			(3, '1', '10', '2026-01-01 00:00:00', '2026-01-01')`,
		`INSERT INTO conversation_request (id, conversation_id, request, status, tags, created_at, updated_at) VALUES
			(1, 1, '""', 'complete', '[]', '2026-02-01 00:00:00', '2026-02-01'),
			(2, 2, '""', 'complete', '[]', '2026-01-15 00:00:00', '2026-01-15')`,
		`INSERT INTO conversation_request_output (request_id, item_type, data, created_at) VALUES
			(1, 'response', '""', '2026-01-20 00:00:00'),
			(2, 'response', '""', '2026-03-01 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[int]string{1: "2026-02-01T00:00:00Z", 2: "2026-03-01T00:00:00Z", 3: "2026-01-01T00:00:00Z"} {
		var got string
		if err := db.QueryRow(`SELECT last_activity_at FROM conversation WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("conversation %d: last activity %q, want %q", id, got, want)
		}
	}
}

// Moving asset bytes out of the table keeps the assets there, with their
// bytes, and lists those no resource names as unlinked again, to be reclaimed
// a day after they were stored. The ids of assets deleted before are not
// given out again. Afterwards an asset with its bytes in the
// table is deleted with its last resource, and one with them in the blob store
// is listed to be reclaimed now, to be deleted with its blob.
func TestAssetsKeepTheirBytesWhenBlobsArrive(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261111000002); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string) {
		t.Helper()
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	exec(`INSERT INTO conversation (id, mesh_id, mesh_version_id, created_at, updated_at, last_activity_at) VALUES (1, '1', '10', '2026-01-01', '2026-01-01', '2026-01-01')`)
	exec(`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, created_at, content_type) VALUES (1, 1, 'a.png', 1, x'01', '2026-01-01', 'image/png'), (2, 1, 'b.png', 1, x'02', '2026-01-01 10:00:00.5-07:00', 'image/png'), (3, 1, 'c.png', 1, x'03', '2026-01-01', 'image/png')`)
	exec(`DELETE FROM conversation_asset WHERE id = 3`)
	exec(`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'file', 1, '', '', '', '', '', '2026-01-01')`)
	if _, err := provider.UpTo(t.Context(), 20261114000001); err != nil {
		t.Fatal(err)
	}

	query := func(q string) string {
		t.Helper()
		var got sql.NullString
		if err := db.QueryRow(q).Scan(&got); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return got.String
	}
	if got := query(`SELECT group_concat(hex(data)) FROM conversation_asset ORDER BY id`); got != "01,02" {
		t.Errorf("asset bytes = %q, want 01,02", got)
	}
	if got := query(`SELECT group_concat(asset_id || ' ' || reclaim_at) FROM conversation_asset_unlinked`); got != "2 2026-01-02 10:00:00.5-07:00" {
		t.Errorf("unlinked assets = %q, want 2 to be reclaimed at 2026-01-02 10:00:00.5-07:00", got)
	}

	exec(`INSERT INTO conversation_asset (size, filename, expose_to_model, blob_key, created_at) VALUES (1, 'd.png', 1, 'key4', '2026-01-01')`)
	if got := query(`SELECT max(id) FROM conversation_asset`); got != "4" {
		t.Errorf("a new asset has id %s, want 4, after the deleted 3", got)
	}
	exec(`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r4', 'file', 4, '', '', '', '', '', '2026-01-01')`)
	before := query(`SELECT NOW()`)
	exec(`DELETE FROM conversation_resource`)
	if got := query(`SELECT group_concat(id) FROM conversation_asset ORDER BY id`); got != "2,4" {
		t.Errorf("assets after their resources are deleted = %q, want 2,4", got)
	}
	if got := query(`SELECT group_concat(asset_id) FROM conversation_asset_unlinked ORDER BY asset_id`); got != "2,4" {
		t.Errorf("unlinked assets after their resources are deleted = %q, want 2,4", got)
	}
	if got := query(`SELECT reclaim_at FROM conversation_asset_unlinked WHERE asset_id = 4`); got < before {
		t.Errorf("the released asset is reclaimed at %s, want now, after %s", got, before)
	}
}

// The content of each asset moves to a blob with the asset's id, whether it
// was in the asset's row or in the blob store. Afterwards an asset is deleted
// with its last resource and takes its blob with it, and the key of content
// in the blob store is queued for the cleanup.
func TestAssetsMoveTheirContentToBlobs(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261114000001); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string) {
		t.Helper()
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	exec(`INSERT INTO conversation (id, mesh_id, mesh_version_id, created_at, updated_at, last_activity_at) VALUES (1, '1', '10', '2026-01-01', '2026-01-01', '2026-01-01')`)
	exec(`INSERT INTO conversation_asset (id, size, filename, expose_to_model, data, blob_key, created_at, content_type) VALUES (1, 1, 'a.png', 1, x'01', NULL, '2026-01-01', 'image/png'), (2, 9, 'b.png', 1, NULL, 'key2', '2026-01-01', 'image/png')`)
	exec(`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'file', 1, '', '', '', '', '', '2026-01-01'), (1, 'r2', 'file', 2, '', '', '', '', '', '2026-01-01')`)
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	query := func(q string) string {
		t.Helper()
		var got sql.NullString
		if err := db.QueryRow(q).Scan(&got); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return got.String
	}
	if got := query(`SELECT group_concat(a.id || ' ' || b.size || ' ' || coalesce(nullif(hex(b.data), ''), '-') || ' ' || coalesce(b.blob_key, '-'), ',' ORDER BY a.id) FROM conversation_asset a JOIN conversation_blob b ON b.id = a.blob_id`); got != "1 1 01 -,2 9 - key2" {
		t.Errorf("assets and their blobs = %q, want 1 1 01 -,2 9 - key2", got)
	}

	exec(`DELETE FROM conversation_resource`)
	if got := query(`SELECT count(*) FROM conversation_asset`) + query(`SELECT count(*) FROM conversation_blob`); got != "00" {
		t.Errorf("after their resources are deleted, %s assets and blobs are left, want none", got)
	}
	if got := query(`SELECT group_concat(blob_key) FROM conversation_blob_pending_delete`); got != "key2" {
		t.Errorf("queued keys = %q, want key2", got)
	}
}

// An asset no resource names is deleted, with its blob, and the key of content
// in the blob store is queued. Afterwards no second resource may name an asset,
// and deleting a resource deletes its asset.
func TestEachAssetBelongsToOneResource(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261117000001); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string) error {
		_, err := db.Exec(stmt)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO conversation (id, mesh_id, mesh_version_id, created_at, updated_at, last_activity_at) VALUES (1, '1', '10', '2026-01-01', '2026-01-01', '2026-01-01')`,
		`INSERT INTO conversation_blob (id, size, data, blob_key, created_at) VALUES (1, 1, x'01', NULL, '2026-01-01'), (2, 9, NULL, 'key2', '2026-01-01')`,
		`INSERT INTO conversation_asset (id, filename, expose_to_model, content_type, blob_id, created_at) VALUES (1, 'a.png', 1, 'image/png', 1, '2026-01-01'), (2, 'b.png', 1, 'image/png', 2, '2026-01-01')`,
		`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r1', 'file', 1, '', '', '', '', '', '2026-01-01')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	query := func(q string) string {
		t.Helper()
		var got sql.NullString
		if err := db.QueryRow(q).Scan(&got); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return got.String
	}
	if got := query(`SELECT group_concat(id) FROM conversation_asset`) + " " + query(`SELECT group_concat(id) FROM conversation_blob`); got != "1 1" {
		t.Errorf("assets and blobs left = %q, want the named asset and its blob, 1 1", got)
	}
	if got := query(`SELECT group_concat(blob_key) FROM conversation_blob_pending_delete`); got != "key2" {
		t.Errorf("queued keys = %q, want key2", got)
	}
	if err := exec(`INSERT INTO conversation_resource (conversation_id, handle, kind, asset_id, source, uri, name, description, mime_type, created_at) VALUES (1, 'r2', 'file', 1, '', '', '', '', '', '2026-01-01')`); err == nil {
		t.Error("a second resource named the asset")
	}
	if err := exec(`DELETE FROM conversation_resource`); err != nil {
		t.Fatal(err)
	}
	if got := query(`SELECT count(*) FROM conversation_asset`) + query(`SELECT count(*) FROM conversation_blob`); got != "00" {
		t.Errorf("after the resource is deleted, %s assets and blobs are left, want none", got)
	}
}
