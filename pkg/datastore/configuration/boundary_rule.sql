-- name: CreateBoundaryRule
INSERT INTO boundary_rule (
    boundary_id,
    position,
    name,
    action,
    when_expression,
    effect,
    message,
    report_only
) VALUES (
    :boundary_id,
    :position,
    :name,
    :action,
    :when_expression,
    :effect,
    :message,
    :report_only
) RETURNING *;

-- name: FindBoundaryRules
SELECT * FROM boundary_rule WHERE boundary_id = :boundary_id ORDER BY position ASC;

-- name: DeleteBoundaryRules
DELETE FROM boundary_rule WHERE boundary_id = :boundary_id;
