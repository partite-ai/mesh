-- name: GetMeshVersionByLabel
SELECT * FROM mesh_version WHERE mesh_id = :mesh_id AND label = :label;

-- name: GetMeshVersion
SELECT * FROM mesh_version WHERE id = :id;

-- name: GetDraftMeshVersion
SELECT * FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true;

-- name: FindDraftMeshVersionsUsingAgent
SELECT * FROM mesh_version mv
WHERE mv.is_draft AND (
    EXISTS (
        SELECT 1 FROM input
        INNER JOIN agent_version av ON av.id = input.agent_version_id
        WHERE input.mesh_version_id = mv.id AND av.agent_id = :agent_id
    )
    OR EXISTS (
        SELECT 1 FROM link
        INNER JOIN agent_version av ON av.id = link.from_agent_version_id OR av.id = link.to_agent_version_id
        WHERE link.mesh_version_id = mv.id AND av.agent_id = :agent_id
    )
)
ORDER BY mv.id;

-- name: GetMeshVersionByOrdinal
SELECT * FROM mesh_version WHERE mesh_id = :mesh_id AND ordinal = :ordinal;

-- name: FindAllMeshVersions
SELECT *, lead(id) OVER (ORDER BY __cursor :order!)  IS NULL AS __last FROM (
    SELECT
        *,
        ordinal as __cursor
    FROM
        mesh_version
    WHERE
        mesh_id = :mesh_id
) mv
WHERE --<when :cursor.IsSet
    __cursor :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM mesh_version_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    __cursor :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllMeshVersionsCount
SELECT 
    COUNT(*)
FROM
    mesh_version
WHERE
    mesh_id = :mesh_id
AND --<when :query.IsSet
  id IN (
    SELECT rowid FROM mesh_version_search(partite_search_query(:query))
  )
--endwhen
;

-- name: UpdateModelSet
UPDATE mesh_version
SET
    model_set_id = :model_set_id,
    updated_at = NOW()
WHERE
    id = :mesh_version_id AND is_draft = true
RETURNING *;

-- name: labelMeshVersion
UPDATE mesh_version
SET 
    label = :label,
    updated_at = NOW()
WHERE
    id = :mesh_version_id
RETURNING *;

-- name: labelDraftMeshVersion
UPDATE mesh_version
SET
    label = :label,
    updated_at = NOW()
WHERE
    mesh_id = :mesh_id
    AND is_draft = true
RETURNING *;

-- name: UnlabelMeshVersion
UPDATE mesh_version
SET
    label = NULL,
    updated_at = CASE WHEN label IS NULL THEN updated_at ELSE NOW() END
WHERE
    id = :mesh_version_id
RETURNING *;

-- name: deleteMeshVersion
DELETE FROM 
    mesh_version
WHERE
    id = :mesh_version_id;

-- name: createMeshVersion
INSERT INTO 
    mesh_version (mesh_id, model_set_id, ordinal, is_draft, created_at, updated_at) 
VALUES 
    (:mesh_id, :model_set_id, (SELECT COALESCE(MAX(ordinal)+1, 1) FROM mesh_version WHERE mesh_id = :mesh_id), :is_draft, NOW(), NOW())
RETURNING *;

-- name: findMeshLinks
SELECT 
    *
FROM
    link
WHERE 
    mesh_version_id = :mesh_version_id

-- name: copyLink
INSERT INTO 
    link (stable_id, mesh_version_id, from_agent_version_id, to_agent_version_id, name, description, transfers_control, updated_at, created_at) 
    SELECT 
        stable_id,
        :target_mesh_version_id,
        from_agent_version_id,
        to_agent_version_id,
        name,
        description,
        transfers_control,
        NOW(),
        NOW()
    FROM 
        link 
    WHERE 
        id = :source_link_id
RETURNING *;

-- name: copyLinkResponses
INSERT INTO 
    link_response (link_id, name, description, message_type, created_at, updated_at) 
    SELECT
        :target_link_id,
        name,
        description,
        message_type,
        NOW(),
        NOW()
    FROM link_response
    WHERE link_id = :source_link_id
RETURNING *;

-- name: findMeshInputs
SELECT 
    *
FROM
    input
WHERE 
    mesh_version_id = :mesh_version_id;

-- name: copyInput
INSERT INTO 
    input (mesh_version_id, agent_version_id, name, created_at, updated_at) 
    SELECT
        :target_mesh_version_id,
        agent_version_id,
        name,
        NOW(),
        NOW()
    FROM 
        input 
    WHERE 
        id = :source_input_id
RETURNING *;

-- name: copyInputResponses
INSERT INTO 
    input_response (input_id, name, description, message_type, created_at, updated_at) 
    SELECT
        :target_input_id,
        name,
        description,
        message_type,
        NOW(),
        NOW()
    FROM 
        input_response
    WHERE 
        input_id = :source_input_id
RETURNING *;

-- name: IsMeshVersion
select exists (
	select 
		1
	from 
		mesh_version
	where
		mesh_version.mesh_id = :mesh_id and mesh_version.id = :mesh_version_id
);