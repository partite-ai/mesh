-- name: CreateLinkResponse
INSERT INTO link_response (
    link_id,
    name,
    description,
    message_type,
    updated_at,
    created_at
) VALUES (
    :link_id,
    :name,
    :description,
    :message_type,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteLinkResponse
DELETE FROM link_response WHERE id = :id;

-- name: UpdateLinkResponse
UPDATE link_response SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :message_type.IsSet
    , message_type = :message_type
    --endwhen
WHERE id = :id
RETURNING *;

-- name: FindResponsesForLink
SELECT * FROM link_response WHERE link_id = :link_id ORDER BY id ASC;

-- name: FindLinkResponsesForMeshVersion
SELECT link_response.* FROM link_response
INNER JOIN link ON link.id = link_response.link_id
WHERE link.mesh_version_id = :mesh_version_id
ORDER BY link_response.id ASC;
