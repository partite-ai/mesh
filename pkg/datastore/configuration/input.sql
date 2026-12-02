-- name: Get
SELECT * FROM input WHERE id = :id;

-- name: CreateInput
INSERT INTO input (
    mesh_version_id,
    name,
    agent_version_id,
    created_at
) VALUES (
    :mesh_version_id,
    :name,
    :agent_version_id,
    NOW()
) RETURNING *;

-- name: FindInputsForMeshVersion
SELECT * FROM input WHERE mesh_version_id = :mesh_version_id;
