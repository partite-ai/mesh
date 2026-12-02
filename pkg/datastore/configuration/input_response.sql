-- name: CreateInputResponse
INSERT INTO input_response (
    input_id,
    name,
    description,
    message_type,
    created_at
) VALUES (
    :input_id,
    :name,
    :description,
    :message_type,
    NOW()
) RETURNING *;

-- name: FindResponsesForInput
SELECT * FROM input_response WHERE input_id = :input_id ORDER BY id ASC;

-- name: FindInputResponsesForMeshVersion
SELECT input_response.* FROM input_response
INNER JOIN input ON input.id = input_response.input_id
WHERE input.mesh_version_id = :mesh_version_id
ORDER BY input_response.id ASC;
