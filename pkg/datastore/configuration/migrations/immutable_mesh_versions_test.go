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

// immutableMeshVersions is the migration that replaces the draft with the
// latest version.
const immutableMeshVersions = 20261202000001

// A mesh's draft becomes its latest version, and every version keeps its
// inputs and links. Going back makes the latest version the draft again.
func TestADraftBecomesTheLatestVersion(t *testing.T) {
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)
	dir := t.TempDir()
	// Foreign keys are left off, so versions can be stored without the mesh
	// and model set they name.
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
	p, err := newProvider(configuration, "sqlite", credentials, prtsqlite.PlaintextSealer{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := p.UpTo(ctx, immutableMeshVersions-1); err != nil {
		t.Fatal(err)
	}

	for _, id := range []int64{1, 2} {
		exec(t, configuration, `INSERT INTO agent_version (id, agent_id, is_latest, ordinal, task_instructions, model_complexity, input_message_type, created_at)
			VALUES (?, ?, 1, 1, 'Help.', 0, '{}', CURRENT_TIMESTAMP)`, id, id)
	}
	exec(t, configuration, `INSERT INTO mesh_version (id, mesh_id, model_set_id, is_draft, ordinal, label, created_at, updated_at)
		VALUES (1, 1, 1, 0, 1, 'v1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	exec(t, configuration, `INSERT INTO mesh_version (id, mesh_id, model_set_id, is_draft, ordinal, created_at, updated_at)
		VALUES (2, 1, 1, 1, 2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	for _, version := range []int64{1, 2} {
		exec(t, configuration, `INSERT INTO input (mesh_version_id, agent_version_id, name, created_at, updated_at)
			VALUES (?, 1, 'ask', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, version)
		exec(t, configuration, `INSERT INTO link (mesh_version_id, from_agent_version_id, to_agent_version_id, name, transfers_control, created_at, updated_at, stable_id)
			VALUES (?, 1, 2, 'consult', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'stable')`, version)
	}

	ids := func(query string) []int64 {
		t.Helper()
		rows, err := configuration.Query(query)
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

	if _, err := p.UpTo(ctx, immutableMeshVersions); err != nil {
		t.Fatal(err)
	}
	if got := ids(`SELECT id FROM mesh_version WHERE is_latest = 1`); !slices.Equal(got, []int64{2}) {
		t.Errorf("latest versions %v, want the draft, 2", got)
	}
	if got := ids(`SELECT mesh_version_id FROM link ORDER BY mesh_version_id`); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("links are in versions %v, want one in each of 1 and 2", got)
	}

	// A new version takes the place of the latest.
	exec(t, configuration, `INSERT INTO mesh_version (id, mesh_id, model_set_id, is_latest, ordinal, created_at, updated_at)
		VALUES (3, 1, 1, 1, 3, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	if got := ids(`SELECT id FROM mesh_version WHERE is_latest = 1`); !slices.Equal(got, []int64{3}) {
		t.Errorf("latest versions %v, want the new one, 3", got)
	}

	if _, err := p.Down(ctx); err != nil {
		t.Fatalf("migrating back: %v", err)
	}
	if got := ids(`SELECT id FROM mesh_version WHERE is_draft = 1`); !slices.Equal(got, []int64{3}) {
		t.Errorf("drafts %v after migrating back, want the latest version, 3", got)
	}
	if got := ids(`SELECT COUNT(*) FROM link WHERE stable_id <> ''`); !slices.Equal(got, []int64{2}) {
		t.Errorf("links with stable IDs %v after migrating back, want 2", got)
	}
}
