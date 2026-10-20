-- name: CreateBoundaryModificationSetTag
INSERT INTO boundary_modification_set_tag (
    modification_id,
    name,
    expression
) VALUES (
    :modification_id,
    :name,
    :expression
) RETURNING *;

-- name: FindBoundaryModificationSetTags
-- The tags every modification of a boundary sets.
SELECT t.* FROM boundary_modification_set_tag t
JOIN boundary_modification m ON m.id = t.modification_id
WHERE m.boundary_id = :boundary_id
ORDER BY t.modification_id ASC, t.name ASC;
