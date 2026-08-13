-- name: CreateParticleArtifact
INSERT INTO particle_artifact (
    name,
    version,
    manifest_json,
    artifact_bytes,
    created_at
) VALUES (
    :name,
    :version,
    :manifest_json,
    :artifact_bytes,
    NOW()
) RETURNING id, name, version, manifest_json, created_at;

-- name: GetParticleArtifact
SELECT id, name, version, manifest_json, created_at
FROM particle_artifact
WHERE id = :id;

-- name: GetParticleArtifactWithBytes
SELECT id, name, version, manifest_json, artifact_bytes, created_at
FROM particle_artifact
WHERE id = :id;

-- name: DeleteParticleArtifact
DELETE FROM particle_artifact WHERE id = :id;

-- name: DeleteOrphanParticleArtifactsOlderThan
-- Sweeps artifacts that no install references and are older than :threshold.
-- Run from cmd/server on a timer.
DELETE FROM particle_artifact
WHERE created_at < :threshold
  AND id NOT IN (SELECT active_artifact_id FROM installed_particle);
