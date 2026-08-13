-- name: CreateLinkResponse
INSERT INTO link_response (
    link_id,
    name,
    description,
    message_type,
    updated_at,
    created_at
) VALUES (
    (SELECT id FROM link WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND from_agent_version_id = :from_agent_version_id AND to_agent_version_id = :to_agent_version_id),
    :name,
    :description,
    :message_type,
    NOW(),
    NOW()
) RETURNING *;

-- name: CreateLinkResponseForLink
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
DELETE FROM 
    link_response
WHERE 
    link_id = (SELECT id FROM link WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND from_agent_version_id = :from_agent_version_id AND to_agent_version_id = :to_agent_version_id)
AND 
    name = :link_response_name;

-- name: DeleteLinkResponsesForLink
DELETE FROM 
    link_response
WHERE 
    link_id = :link_id;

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
WHERE 
    link_id = (SELECT id FROM link WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND from_agent_version_id = :from_agent_version_id AND to_agent_version_id = :to_agent_version_id)
AND 
    name = :link_response_name
RETURNING *;

-- name: FindResponsesForLink
SELECT * FROM link_response WHERE link_id = :link_id ORDER BY id ASC;