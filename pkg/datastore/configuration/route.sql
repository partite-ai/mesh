-- name: Get
SELECT 
    * 
FROM
    route
WHERE
    id = :id;

-- name: FindByMesh
-- Every route of one mesh, for a save that reconciles them as a set.
SELECT *
FROM route
WHERE mesh_id = :mesh_id
ORDER BY id ASC;

-- name: Create 
INSERT INTO route (
    name,
    description,
    mesh_id,
    segments,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :mesh_id,
    :segments,
    NOW(),
    NOW()
) RETURNING *;

-- name: Update
UPDATE route
SET
    --when :name.IsSet
    name = :name,
    --endwhen

    --when :description.IsSet
    description = :description,
    --endwhen

    --when :segments.IsSet
    segments = :segments,
    --endwhen

    updated_at = NOW()
WHERE
    id = :id
RETURNING *;

-- name: Delete
DELETE FROM 
    route
WHERE
    id = :id;
    
-- name: FindAll
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!) IS NULL AS __last
FROM
    route
WHERE
    1=1
AND --<when :cursor.IsSet
    :order_by! :order!compare :cursor
--endwhen
AND --<when :mesh_id.IsSet
    mesh_id=:mesh_id
--endwhen
AND --<when :query.IsSet
  id IN (
    SELECT rowid FROM route_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllCount
SELECT 
    COUNT(*) 
FROM 
    route
WHERE
    1=1
AND --<when :mesh_id.IsSet
    mesh_id=:mesh_id
--endwhen
AND --<when :query.IsSet
    id IN (
        SELECT rowid FROM route_search(partite_search_query(:query))
    )
--endwhen
;