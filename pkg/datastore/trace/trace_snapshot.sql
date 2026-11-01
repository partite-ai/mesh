-- name: CreateSnapshot
-- A snapshot with the same hash is the same snapshot: a second insert of one
-- inserts nothing and returns no row.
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
)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: getSnapshotIDByHash
SELECT id FROM trace_snapshot WHERE hash = :hash :lock!;

-- name: GetByID
SELECT * FROM trace_snapshot WHERE id = :id;
-- name: deleteUnusedSnapshots
DELETE FROM trace_snapshot
WHERE id IN (
    SELECT id FROM trace_snapshot
    WHERE NOT EXISTS (SELECT 1 FROM trace WHERE trace.snapshot_id = trace_snapshot.id)
    :lock!
);
