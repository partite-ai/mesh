-- name: CreateBoundary
INSERT INTO boundary (
    name,
    description,
    report_only,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :report_only,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateBoundary
UPDATE boundary SET
    name = :name,
    description = :description,
    report_only = :report_only,
    updated_at = NOW()
WHERE
    id = :id
RETURNING *;

-- name: GetBoundary
SELECT * FROM boundary WHERE id = :id;

-- name: DeleteBoundary
DELETE FROM boundary WHERE id = :id;

-- name: FindAllBoundariesCount
SELECT COUNT(*) FROM boundary
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM boundary_search(partite_search_query(:query))
  )
--endwhen
;

-- name: FindAllBoundaries
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!) IS NULL AS __last
FROM
    boundary
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM boundary_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindMeshBoundaries
SELECT boundary.* FROM boundary
JOIN mesh_boundary ON mesh_boundary.boundary_id = boundary.id
WHERE mesh_boundary.mesh_id = :mesh_id
ORDER BY boundary.name ASC;

-- name: FindAccessPointBoundaries
SELECT boundary.* FROM boundary
JOIN access_point_boundary ON access_point_boundary.boundary_id = boundary.id
WHERE access_point_boundary.access_point_id = :access_point_id
ORDER BY boundary.name ASC;

-- name: FindBoundaryMeshIDs
SELECT mesh_id FROM mesh_boundary WHERE boundary_id = :boundary_id ORDER BY mesh_id ASC;

-- name: FindBoundaryAccessPointIDs
SELECT access_point_id FROM access_point_boundary WHERE boundary_id = :boundary_id ORDER BY access_point_id ASC;

-- name: DetachMeshBoundaries
DELETE FROM mesh_boundary WHERE mesh_id = :mesh_id;

-- name: AttachMeshBoundary
INSERT INTO mesh_boundary (mesh_id, boundary_id) VALUES (:mesh_id, :boundary_id);

-- name: DetachAccessPointBoundaries
DELETE FROM access_point_boundary WHERE access_point_id = :access_point_id;

-- name: AttachAccessPointBoundary
INSERT INTO access_point_boundary (access_point_id, boundary_id) VALUES (:access_point_id, :boundary_id);
