-- name: CreateInputResponse
INSERT INTO input_response (
    input_id,
    name,
    description,
    message_type,
    updated_at,
    created_at
) VALUES (
    (SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND name = :input_name),
    :name,
    :description,
    :message_type,
    NOW(),
    NOW()
) RETURNING *;

-- name: CreateInputResponseForInput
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
DELETE FROM input_response
WHERE input_id = (SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND name = :input_name)
  AND name = :input_response_name;

-- name: DeleteInputResponsesForInput
DELETE FROM input_response
WHERE input_id = :input_id;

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
WHERE 
    input_id = (SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND name = :input_name)
    AND name = :input_response_name
RETURNING *;

-- name: FindResponsesForInput
SELECT * FROM input_response WHERE input_id = :input_id ORDER BY id ASC;