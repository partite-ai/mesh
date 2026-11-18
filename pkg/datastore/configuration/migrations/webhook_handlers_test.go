package migrations

import (
	"context"
	"testing"
)

// wasmComponentHandlersDropped is the migration that deletes wasm-component
// webhook handlers.
const wasmComponentHandlersDropped = 20261117000002

// A wasm-component handler is deleted with its artifact and the artifact's
// blob. A javascript handler is kept.
func TestWasmComponentWebhookHandlersAreDeleted(t *testing.T) {
	d := oldDatabases(t)
	p, err := newProvider(d.configuration, "sqlite", d.credentials, d.sealer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), wasmComponentHandlersDropped-1); err != nil {
		t.Fatal(err)
	}
	exec(t, d.configuration, `INSERT INTO mesh (id, name, created_at, updated_at) VALUES (1, 'hooks', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO webhook_destination (id, name, external_id, mesh_id, input_name, created_at, updated_at)
		VALUES (1, 'script', 'd1', 1, 'event', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		       (2, 'component', 'd2', 1, 'event', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO configuration_blob (id, size, data, created_at)
		VALUES (1, 1, X'61', CURRENT_TIMESTAMP), (2, 1, X'62', CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO webhook_handler_artifact (id, blob_id, artifact_sha256, created_at)
		VALUES (1, 1, 'sha1', CURRENT_TIMESTAMP), (2, 2, 'sha2', CURRENT_TIMESTAMP)`)
	exec(t, d.configuration, `INSERT INTO webhook_handler (id, webhook_destination_id, type, artifact_id, created_at, updated_at)
		VALUES (1, 1, 'javascript', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		       (2, 2, 'wasm-component', 2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)

	if err := Migrate(d.configuration, "sqlite", d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"webhook_handler", "webhook_handler_artifact", "configuration_blob"} {
		var got string
		if err := d.configuration.QueryRow(`SELECT group_concat(id) FROM ` + table).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != "1" {
			t.Errorf("%s rows left = %q, want only the javascript handler's", table, got)
		}
	}
}
