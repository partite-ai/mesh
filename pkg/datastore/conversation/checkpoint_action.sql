-- name: CreateCheckpointAction
INSERT INTO
    checkpoint_action(checkpoint_id, action_id, idx, action_type, target, input, created_at)
VALUES
    (:checkpoint_id, :action_id, :idx, :action_type, :target, :input, NOW())
RETURNING *;

-- name: FindCheckpointActionsByCheckpoint
SELECT * FROM checkpoint_action WHERE checkpoint_id = :checkpoint_id ORDER BY idx;
