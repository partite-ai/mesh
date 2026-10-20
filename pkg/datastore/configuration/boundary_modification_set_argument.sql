-- name: CreateBoundaryModificationSetArgument
INSERT INTO boundary_modification_set_argument (
    modification_id,
    name,
    expression
) VALUES (
    :modification_id,
    :name,
    :expression
) RETURNING *;

-- name: FindBoundaryModificationSetArguments
-- The arguments every modification of a boundary sets.
SELECT a.* FROM boundary_modification_set_argument a
JOIN boundary_modification m ON m.id = a.modification_id
WHERE m.boundary_id = :boundary_id
ORDER BY a.modification_id ASC, a.name ASC;
