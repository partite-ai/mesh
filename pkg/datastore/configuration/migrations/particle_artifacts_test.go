package migrations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// An artifact uploaded before digests were kept gets the digest of its bytes.
func TestOldParticleArtifactsAreDigested(t *testing.T) {
	d := oldDatabases(t)
	p, err := newProvider(d.configuration, "sqlite", d.credentials, d.sealer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), particleArtifactsDigested-1); err != nil {
		t.Fatal(err)
	}
	exec(t, d.configuration, `INSERT INTO particle_artifact (id, name, version, manifest_json, artifact_bytes, created_at)
		VALUES (1, 'first', '1.0.0', '{}', X'616263', CURRENT_TIMESTAMP), (2, 'second', '1.0.0', '{}', X'', CURRENT_TIMESTAMP)`)

	if err := Migrate(d.configuration, "sqlite", d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}

	for id, content := range map[int64]string{1: "abc", 2: ""} {
		var got string
		if err := d.configuration.QueryRow(`SELECT artifact_sha256 FROM particle_artifact WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(content))
		if want := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("artifact %d has digest %q, want %q", id, got, want)
		}
	}
}
