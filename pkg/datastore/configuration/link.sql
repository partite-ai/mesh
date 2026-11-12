-- name: Get
SELECT * FROM link WHERE id = :id;

-- name: GetDraftLinkByStableID
SELECT link.* FROM link
INNER JOIN mesh_version mv ON link.mesh_version_id = mv.id
WHERE mv.is_draft AND link.stable_id = :stable_id;

-- name: CreateLink
INSERT INTO link (
    mesh_version_id,
    name,
    description,
    from_agent_version_id,
    to_agent_version_id,
    transfers_control,
    updated_at,
    created_at
) VALUES (
    :mesh_version_id,
    :name,
    :description,
    :from_agent_version_id,
    :to_agent_version_id,
    :transfers_control,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteLink
DELETE FROM link WHERE id = :id;

-- name: FindLinksForMeshVersion
SELECT * FROM link WHERE mesh_version_id = :mesh_version_id;

-- name: FindOutboundLinksForAgentVersion
SELECT * FROM link WHERE from_agent_version_id = :agent_version_id;

-- name: FindInboundLinksForAgentVersion
SELECT * FROM link WHERE to_agent_version_id = :agent_version_id;

-- name: UpdateLink
UPDATE link SET
    updated_at = NOW()

    --when :name.IsSet
    ,name = :name
    --endwhen

    --when :description.IsSet
    ,description = :description
    --endwhen

    --when :transfers_control.IsSet
    ,transfers_control = :transfers_control
    --endwhen

    --when :new_from_agent_version_id.IsSet
    ,from_agent_version_id = :new_from_agent_version_id
    --endwhen

    --when :new_to_agent_version_id.IsSet
    ,to_agent_version_id = :new_to_agent_version_id
    --endwhen
WHERE id = :id
RETURNING *;
