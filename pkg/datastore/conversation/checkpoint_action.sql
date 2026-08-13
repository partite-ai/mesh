-- name: CreateCheckpointAction
INSERT INTO 
    checkpoint_action(checkpoint_id, action_id, status, action_type, target, input, results, is_error, created_at, updated_at)
VALUES 
    (:checkpoint_id, :action_id, :status, :action_type, :target, :input, :results, :is_error, NOW(), NOW())
RETURNING *;

-- name: FindCheckpointActionsByCheckpoint
SELECT 
    *
FROM
    checkpoint_action
WHERE
    checkpoint_id = :checkpoint_id;

-- name: completeCheckpointAction
UPDATE 
    checkpoint_action
SET
    status = 'complete',
    results = :results,
    is_error = :is_error,
    updated_at = NOW()
WHERE
    checkpoint_id = :checkpoint_id
    AND action_id = :action_id
;

-- name: getPendingCount
SELECT COUNT(*) FROM checkpoint_action WHERE checkpoint_id = :checkpoint_id AND status = 'pending';