-- name: createMesh
INSERT INTO mesh (
    name,
    description,
    tags,
    memory_store_id,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :tags,
    :memory_store_id,
    NOW(),
    NOW()
) RETURNING *;

-- name: createInitialMeshVersion
INSERT INTO 
    mesh_version (mesh_id, model_set_id, ordinal, is_draft, created_at, updated_at) 
VALUES 
    (:mesh_id, :model_set_id, 1, true, NOW(), NOW());

-- name: GetMesh
SELECT * FROM mesh WHERE id = :id;

-- name: FindAllMeshes
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    mesh
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM mesh_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllMeshesCount
SELECT COUNT(*) FROM mesh
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM mesh_search(partite_search_query(:query))
  )
--endwhen
;

-- name: UpdateMesh
UPDATE mesh SET
    updated_at = NOW()
    --when :name.IsSet
    ,name = :name
    --endwhen

    --when :description.IsSet
    ,description = :description
    --endwhen

    --when :tags.IsSet
    ,tags = :tags
    --endwhen

    --when :memory_store_id.IsSet
    ,memory_store_id = :memory_store_id
    --endwhen
WHERE
    id = :id
RETURNING *;

-- name: DeleteMesh
DELETE FROM mesh
WHERE
    id = :mesh_id;

-- name: FindVersionLabels
SELECT DISTINCT label FROM mesh_version WHERE mesh_id = :mesh_id AND label IS NOT NULL;

-- name: FindMeshForVersion
SELECT m.* FROM mesh m JOIN mesh_version mv ON m.id = mv.mesh_id WHERE mv.id = :mesh_version_id;

