-- name: CreateLinkResponse
INSERT INTO link_response (
    link_id,
    name,
    description,
    message_type,
    created_at
) VALUES (
    :link_id,
    :name,
    :description,
    :message_type,
    NOW()
) RETURNING *;

-- name: FindResponsesForLink
SELECT * FROM link_response WHERE link_id = :link_id ORDER BY id ASC;

-- name: FindLinkResponsesForMeshVersion
SELECT link_response.* FROM link_response
INNER JOIN link ON link.id = link_response.link_id
WHERE link.mesh_version_id = :mesh_version_id
ORDER BY link_response.id ASC;
