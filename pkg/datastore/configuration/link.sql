-- name: Get
SELECT * FROM link WHERE id = :id;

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
    (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true),
    :name,
    :description,
    CASE 
        WHEN :from_agent_version_id.IsSet THEN :from_agent_version_id 
        ELSE (
            SELECT id FROM agent_version 
            WHERE agent_id = :from_agent_id AND is_latest = true
        )
    END,
    CASE 
        WHEN :to_agent_version_id.IsSet THEN :to_agent_version_id 
        ELSE (
            SELECT id FROM agent_version 
            WHERE agent_id = :to_agent_id AND is_latest = true
        )
    END,
    :transfers_control,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteLinkByUniqueKey
DELETE FROM link 
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true)
    AND from_agent_version_id = :from_agent_version_id
    AND to_agent_version_id = :to_agent_version_id
RETURNING *;

-- name: DeleteLinkByStableID
WITH link_to_delete AS (
    SELECT link.id FROM link
    INNER JOIN mesh_version mv ON link.mesh_version_id = mv.id
    WHERE mv.is_draft AND link.stable_id = :stable_id
)
DELETE FROM link
WHERE
    id IN (SELECT id FROM link_to_delete)
RETURNING *;

-- name: FindLinksForMeshVersion
SELECT * FROM link WHERE mesh_version_id = :mesh_version_id;

-- name: FindOutboundLinksForAgentVersion
SELECT * FROM link WHERE from_agent_version_id = :agent_version_id;

-- name: FindInboundLinksForAgentVersion
SELECT * FROM link WHERE to_agent_version_id = :agent_version_id;

-- name: UpdateLinkByUniqueKey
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
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true)
    AND from_agent_version_id = :from_agent_version_id
    AND to_agent_version_id = :to_agent_version_id
RETURNING *;

-- name: UpdateLinkByStableID
WITH link_to_update AS (
    SELECT link.id FROM link
    INNER JOIN mesh_version mv ON link.mesh_version_id = mv.id
    WHERE mv.is_draft AND link.stable_id = :stable_id
)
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
WHERE
    id IN (SELECT id FROM link_to_update)
RETURNING *;

-- name: UpdateMeshLinkFromAgentVersions
UPDATE link SET
    from_agent_version_id = :new_agent_version_id,
    updated_at = NOW()
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND from_agent_version_id = :from_agent_version_id

-- name: UpdateMeshLinkToAgentVersions
UPDATE link SET
    to_agent_version_id = :new_agent_version_id,
    updated_at = NOW()
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND to_agent_version_id = :to_agent_version_id

-- name: UpdateDraftAgentVersions
UPDATE link SET
    from_agent_version_id = CASE 
        WHEN lav.id = link.from_agent_version_id
        THEN :new_agent_version_id 
        ELSE from_agent_version_id 
    END,
    to_agent_version_id = CASE 
        WHEN lav.id = link.to_agent_version_id
        THEN :new_agent_version_id 
        ELSE to_agent_version_id 
    END,
    updated_at = NOW()
FROM
    mesh_version,
    agent_version lav,
    agent_version nav
WHERE link.mesh_version_id = mesh_version.id AND mesh_version.is_draft
    AND (lav.id = link.from_agent_version_id OR lav.id = link.to_agent_version_id)
    AND lav.agent_id = nav.agent_id
    AND nav.id = :new_agent_version_id;

-- name: AgentVersionLinkCount
SELECT COUNT(*) FROM link
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND (from_agent_version_id = :agent_version_id OR to_agent_version_id = :agent_version_id);
