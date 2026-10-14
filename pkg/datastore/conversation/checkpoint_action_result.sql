-- name: insertCheckpointActionResult
-- An action has at most one result: a second inserts nothing and returns no
-- row.
INSERT INTO
    checkpoint_action_result(checkpoint_id, action_id, results, is_error, created_at)
VALUES
    (:checkpoint_id, :action_id, :results, :is_error, NOW())
ON CONFLICT (checkpoint_id, action_id) DO NOTHING
RETURNING *;

-- name: findCheckpointActionResults
SELECT * FROM checkpoint_action_result WHERE checkpoint_id = :checkpoint_id;
