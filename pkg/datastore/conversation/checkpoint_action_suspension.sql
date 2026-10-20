-- name: insertCheckpointActionSuspension
-- A suspension is written at most once: a second with the same seq inserts
-- nothing and returns no row.
INSERT INTO
    checkpoint_action_suspension(checkpoint_id, action_id, seq, wait_name, state, created_at)
VALUES
    (:checkpoint_id, :action_id, :seq, :wait_name, :state, NOW())
ON CONFLICT (checkpoint_id, action_id, seq) DO NOTHING
RETURNING *;

-- name: findCheckpointActionSuspensions
SELECT * FROM checkpoint_action_suspension WHERE checkpoint_id = :checkpoint_id ORDER BY action_id, seq;
