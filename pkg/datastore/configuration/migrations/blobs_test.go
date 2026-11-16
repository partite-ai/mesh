package migrations

import (
	"context"
	"testing"
)

// configurationBlobsAdded is the migration that moves the content of
// artifacts and skill files to blobs.
const configurationBlobsAdded = 20261117000001

// The content of each particle artifact, webhook handler artifact and skill
// file moves to a blob of its own. Afterwards deleting a row deletes its blob,
// a skill file given a new blob deletes its old one, and the key of content in
// the blob store is queued for the cleanup.
func TestContentMovesToBlobs(t *testing.T) {
	d := oldDatabases(t)
	p, err := newProvider(d.configuration, "sqlite", d.credentials, d.sealer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), configurationBlobsAdded-1); err != nil {
		t.Fatal(err)
	}
	exec(t, d.configuration, `INSERT INTO particle_artifact (id, name, version, manifest_json, artifact_bytes, artifact_sha256, created_at)
		VALUES (1, 'tools', '1.0.0', '{}', X'616263', 'sha', CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO webhook_handler_artifact (id, artifact_bytes, artifact_sha256, created_at)
		VALUES (1, X'636f6465', 'sha', CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO skill (id, name, declared_name, description, instructions, created_at, updated_at)
		VALUES (1, 'haiku', 'haiku', '', '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO skill_file (id, skill_id, path, content, created_at, updated_at)
		VALUES (1, 1, 'SKILL.md', 'Five, seven, five.', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)

	if err := Migrate(d.configuration, "sqlite", d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}

	query := func(q string) string {
		t.Helper()
		var got string
		if err := d.configuration.QueryRow(q).Scan(&got); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return got
	}
	for table, want := range map[string]string{
		"particle_artifact":        "3 abc",
		"webhook_handler_artifact": "4 code",
		"skill_file":               "18 Five, seven, five.",
	} {
		got := query(`SELECT configuration_blob.size || ' ' || CAST(configuration_blob.data AS TEXT) FROM ` + table + ` JOIN configuration_blob ON configuration_blob.id = ` + table + `.blob_id`)
		if got != want {
			t.Errorf("the blob of the %s row holds %q, want %q", table, got, want)
		}
	}
	if got := query(`SELECT COUNT(*) FROM configuration_blob`); got != "3" {
		t.Errorf("%s blobs, want one for each row", got)
	}

	// The particle artifact's content is moved to the blob store, as if it
	// were stored there, before the artifact is deleted.
	exec(t, d.configuration, `UPDATE configuration_blob SET data = NULL, blob_key = 'tools-key'
		WHERE id = (SELECT blob_id FROM particle_artifact WHERE id = 1)`)
	exec(t, d.configuration, `DELETE FROM particle_artifact WHERE id = 1`)
	exec(t, d.configuration, `DELETE FROM webhook_handler_artifact WHERE id = 1`)
	exec(t, d.configuration, `INSERT INTO configuration_blob (id, size, data, created_at) VALUES (100, 3, X'6e6577', CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `UPDATE skill_file SET blob_id = 100 WHERE id = 1`)
	if got := query(`SELECT group_concat(id) FROM configuration_blob`); got != "100" {
		t.Errorf("blobs left = %q, want only the skill file's new blob", got)
	}
	if got := query(`SELECT group_concat(blob_key) FROM configuration_blob_pending_delete`); got != "tools-key" {
		t.Errorf("queued keys = %q, want the particle artifact's", got)
	}

	exec(t, d.configuration, `DELETE FROM skill WHERE id = 1`)
	if got := query(`SELECT COUNT(*) FROM configuration_blob`); got != "0" {
		t.Errorf("deleting the skill left %s blobs, want none", got)
	}
}
