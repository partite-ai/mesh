-- name: insertCheckpointActionSuspension
-- An action is suspended at most once: a second inserts nothing and returns no
-- row.
INSERT INTO
    checkpoint_action_suspension(checkpoint_id, action_id, created_at)
VALUES
    (:checkpoint_id, :action_id, NOW())
ON CONFLICT (checkpoint_id, action_id) DO NOTHING
RETURNING *;

-- name: findCheckpointActionSuspensions
SELECT * FROM checkpoint_action_suspension WHERE checkpoint_id = :checkpoint_id;
