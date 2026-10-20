-- name: CreateBoundaryModification
INSERT INTO boundary_modification (
    boundary_id,
    position,
    name,
    action,
    when_expression,
    set_tracing_expression
) VALUES (
    :boundary_id,
    :position,
    :name,
    :action,
    :when_expression,
    :set_tracing_expression
) RETURNING *;

-- name: FindBoundaryModifications
SELECT * FROM boundary_modification WHERE boundary_id = :boundary_id ORDER BY position ASC;

-- name: DeleteBoundaryModifications
-- Deletes the modifications of a boundary, with the tags and arguments they
-- set.
DELETE FROM boundary_modification WHERE boundary_id = :boundary_id;
