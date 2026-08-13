-- name: Get
SELECT 
    * 
FROM
    route
WHERE
    id = $id;

-- name: Create 
INSERT INTO route (
    name,
    description,
    enabled,
    mesh_id,
    segments,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :enabled,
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

    --when :name.IsSet
    enabled = :enabled,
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
select 
    *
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