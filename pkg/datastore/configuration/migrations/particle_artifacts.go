package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
)

// particleArtifactsDigested is the migration that keeps the SHA-256 digest of
// each particle artifact, so the digest is read rather than computed from the
// artifact's bytes.
const particleArtifactsDigested = 20261110000001

// digestParticleArtifacts adds the digest column and writes the digest of each
// artifact the database already has. It reads one artifact's bytes at a time.
func digestParticleArtifacts(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE particle_artifact ADD COLUMN artifact_sha256 TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM particle_artifact`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		var artifact []byte
		if err := tx.QueryRowContext(ctx, `SELECT artifact_bytes FROM particle_artifact WHERE id = ?`, id).Scan(&artifact); err != nil {
			return err
		}
		sum := sha256.Sum256(artifact)
		if _, err := tx.ExecContext(ctx, `UPDATE particle_artifact SET artifact_sha256 = ? WHERE id = ?`, hex.EncodeToString(sum[:]), id); err != nil {
			return err
		}
	}
	return nil
}
