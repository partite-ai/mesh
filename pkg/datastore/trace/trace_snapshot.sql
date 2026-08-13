-- name: CreateSnapshot
INSERT INTO trace_snapshot (
    name,
    description,
    mesh_id,
    mesh_version_id,
    mesh_version_ordinal,
    mesh_config,
    hash,
    created_at
)
VALUES (
    :name,
    :description,
    :mesh_id,
    :mesh_version_id,
    :mesh_version_ordinal,
    :mesh_config,
    :hash,
    NOW()
) RETURNING *;

-- name: GetSnapshotIDByHash
SELECT id FROM trace_snapshot WHERE hash = :hash;

-- name: GetByID
SELECT * FROM trace_snapshot WHERE id = :id;