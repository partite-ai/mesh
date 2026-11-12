-- name: CreateInputResponse
INSERT INTO input_response (
    input_id,
    name,
    description,
    message_type,
    updated_at,
    created_at
) VALUES (
    :input_id,
    :name,
    :description,
    :message_type,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteInputResponse
DELETE FROM input_response WHERE id = :id;

-- name: UpdateInputResponse
UPDATE input_response SET
    updated_at = NOW()

    --when :name.IsSet
    ,name = :name
    --endwhen

    --when :description.IsSet
    ,description = :description
    --endwhen

    --when :message_type.IsSet
    ,message_type = :message_type
    --endwhen
WHERE id = :id
RETURNING *;

-- name: FindResponsesForInput
SELECT * FROM input_response WHERE input_id = :input_id ORDER BY id ASC;

-- name: FindInputResponsesForMeshVersion
SELECT input_response.* FROM input_response
INNER JOIN input ON input.id = input_response.input_id
WHERE input.mesh_version_id = :mesh_version_id
ORDER BY input_response.id ASC;
