package migrations

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	credentialmigrations "github.com/partite-ai/mesh/pkg/datastore/credential/migrations"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"
)

// meshVersionsIndexed is the migration that indexes new mesh versions for
// search.
const meshVersionsIndexed = 20261116000001

// A mesh version stored before the fix is found by search once it runs, and so
// is one stored after it, which before was found only once it was updated.
func TestNewMeshVersionsAreFoundBySearch(t *testing.T) {
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)
	dir := t.TempDir()
	// Foreign keys are left off, so a mesh version can be stored without the
	// mesh and model set it names.
	configuration, err := sql.Open("sqlite", "file:"+dir+"/mesh.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { configuration.Close() })
	credentials, err := sql.Open("sqlite", "file:"+dir+"/credentials.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { credentials.Close() })
	if err := credentialmigrations.Migrate(credentials, "sqlite"); err != nil {
		t.Fatal(err)
	}
	sealer := prtsqlite.PlaintextSealer{}
	p, err := newProvider(configuration, "sqlite", credentials, sealer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), meshVersionsIndexed-1); err != nil {
		t.Fatal(err)
	}

	addVersion := func(id, ordinal int64) {
		t.Helper()
		exec(t, configuration, `INSERT INTO mesh_version (id, mesh_id, model_set_id, is_draft, ordinal, created_at, updated_at)
			VALUES (?, 1, 1, 0, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, id, ordinal)
	}
	found := func(ordinal string) []int64 {
		t.Helper()
		rows, err := configuration.Query(`SELECT rowid FROM mesh_version_search WHERE mesh_version_search MATCH ?`, `ordinal:"`+ordinal+`"`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}

	addVersion(1, 41)
	if err := Migrate(configuration, "sqlite", credentials, sealer); err != nil {
		t.Fatal(err)
	}
	addVersion(2, 42)

	for ordinal, want := range map[string][]int64{"41": {1}, "42": {2}} {
		if got := found(ordinal); !slices.Equal(got, want) {
			t.Errorf("searching for ordinal %s found %v, want %v", ordinal, got, want)
		}
	}
}
