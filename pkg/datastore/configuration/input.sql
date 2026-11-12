-- name: Get
SELECT * FROM input WHERE id = :id;

-- name: CreateInput
INSERT INTO input (
    mesh_version_id,
    name,
    agent_version_id,
    updated_at,
    created_at
) VALUES (
    :mesh_version_id,
    :name,
    :agent_version_id,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteInput
DELETE FROM input WHERE id = :id;

-- name: FindInputsForMeshVersion
SELECT * FROM input WHERE mesh_version_id = :mesh_version_id;

-- name: UpdateInput
UPDATE input SET
    updated_at = NOW()

    --when :new_input_name.IsSet
    ,name = :new_input_name
    --endwhen

    --when :new_agent_version_id.IsSet
    ,agent_version_id = :new_agent_version_id
    --endwhen

WHERE id = :id RETURNING *;
