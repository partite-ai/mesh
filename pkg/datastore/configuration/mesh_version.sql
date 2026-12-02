-- name: GetMeshVersionByLabel
SELECT * FROM mesh_version WHERE mesh_id = :mesh_id AND label = :label;

-- name: GetMeshVersion
SELECT * FROM mesh_version WHERE id = :id;

-- name: GetLatestMeshVersion
SELECT * FROM mesh_version WHERE mesh_id = :mesh_id AND is_latest = true;

-- name: FindLatestMeshVersionsUsingAgent
SELECT * FROM mesh_version mv
WHERE mv.is_latest AND (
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

-- name: LabelMeshVersion
UPDATE mesh_version
SET
    label = :label,
    updated_at = NOW()
WHERE
    id = :mesh_version_id
RETURNING *;

-- name: UnlabelMeshVersion
UPDATE mesh_version
SET
    label = NULL,
    updated_at = CASE WHEN label IS NULL THEN updated_at ELSE NOW() END
WHERE
    id = :mesh_version_id
RETURNING *;

-- name: DeleteMeshVersion
DELETE FROM 
    mesh_version
WHERE
    id = :mesh_version_id;

-- name: CreateMeshVersion
INSERT INTO
    mesh_version (mesh_id, model_set_id, ordinal, is_latest, created_at, updated_at)
VALUES
    (:mesh_id, :model_set_id, (SELECT COALESCE(MAX(ordinal)+1, 1) FROM mesh_version WHERE mesh_id = :mesh_id), true, NOW(), NOW())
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