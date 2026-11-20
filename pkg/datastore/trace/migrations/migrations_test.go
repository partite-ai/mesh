package migrations

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// A trace stored before activity was recorded gets the time of the latest
// request added to it, or its own when it has none.
func TestTracesGetTheirLastActivity(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db")))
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

// A snapshot stored with numeric IDs gets external ones, in its columns and
// in its JSON, and a hash of its new JSON. The trace that ran on it keeps it.
func TestSnapshotsGetExternalIDs(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "test.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := newProvider(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), snapshotIDsExternal-1); err != nil {
		t.Fatal(err)
	}
	numericConfig := `{"ID":7,"Name":"m","Description":null,"VersionID":8,"VersionOrdinal":2,"ModelSetID":9,` +
		`"Agents":[{"ID":10,"Name":"a","Description":"d","VersionID":11,"Ordinal":1,"Label":null,"Identity":null,"TaskInstructions":"t","InputMessageType":{"type":"object"}}],` +
		`"Inputs":[{"ID":12,"AgentID":10,"AgentVersionID":11,"Name":"in","Responses":[{"ID":13,"Name":"r","Description":"","MessageType":{"type":"object"}}]}],` +
		`"Links":[{"ID":14,"FromAgentID":10,"FromAgentVersionID":11,"ToAgentID":10,"ToAgentVersionID":11,"Name":"l","Description":null,"TransfersControl":true,"Responses":[]}]}`
	for _, stmt := range []string{
		`INSERT INTO trace_snapshot (id, name, mesh_id, mesh_version_id, mesh_version_ordinal, mesh_config, hash, created_at)
			VALUES (1, 'm', 7, 8, 2, '` + numericConfig + `', 'old', '2026-01-01 00:00:00')`,
		`INSERT INTO trace (id, conversation_id, snapshot_id, created_at, last_activity_at) VALUES (1, 'c', 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %s: %v", stmt, err)
		}
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	var meshID, meshVersionID, config, hash string
	if err := db.QueryRow(`SELECT mesh_id, mesh_version_id, mesh_config, hash FROM trace_snapshot WHERE id = 1`).Scan(&meshID, &meshVersionID, &config, &hash); err != nil {
		t.Fatal(err)
	}
	if want := configuration.MeshID(7).ExternalRepresentation(); meshID != want {
		t.Errorf("mesh_id = %q, want %q", meshID, want)
	}
	if want := configuration.MeshVersionID(8).ExternalRepresentation(); meshVersionID != want {
		t.Errorf("mesh_version_id = %q, want %q", meshVersionID, want)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte(config))); hash != want {
		t.Errorf("hash = %q, want the hash of the new JSON %q", hash, want)
	}
	var external externalMeshSnapshot
	if err := json.Unmarshal([]byte(config), &external); err != nil {
		t.Fatal(err)
	}
	if len(external.Agents) != 1 || len(external.Inputs) != 1 || len(external.Inputs[0].Responses) != 1 || len(external.Links) != 1 {
		t.Fatalf("the snapshot lost parts: %s", config)
	}
	for name, ids := range map[string][2]string{
		"model set":      {external.ModelSetID, configuration.ModelSetID(9).ExternalRepresentation()},
		"agent":          {external.Agents[0].ID, configuration.AgentID(10).ExternalRepresentation()},
		"agent version":  {external.Agents[0].VersionID, configuration.AgentVersionID(11).ExternalRepresentation()},
		"input":          {external.Inputs[0].ID, configuration.InputID(12).ExternalRepresentation()},
		"input agent":    {external.Inputs[0].AgentID, configuration.AgentID(10).ExternalRepresentation()},
		"input response": {external.Inputs[0].Responses[0].ID, configuration.InputResponseID(13).ExternalRepresentation()},
		"link":           {external.Links[0].ID, configuration.LinkID(14).ExternalRepresentation()},
		"link to":        {external.Links[0].ToAgentVersionID, configuration.AgentVersionID(11).ExternalRepresentation()},
	} {
		if ids[0] != ids[1] {
			t.Errorf("%s ID = %q, want %q", name, ids[0], ids[1])
		}
	}
	if string(external.Agents[0].InputMessageType) != `{"type":"object"}` {
		t.Errorf("the agent's input message type is %s", external.Agents[0].InputMessageType)
	}

	var snapshotID int64
	if err := db.QueryRow(`SELECT snapshot_id FROM trace WHERE id = 1`).Scan(&snapshotID); err != nil || snapshotID != 1 {
		t.Errorf("the trace's snapshot is %d (%v), want 1", snapshotID, err)
	}
}
