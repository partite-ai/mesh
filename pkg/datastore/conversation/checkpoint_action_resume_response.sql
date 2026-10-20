-- name: insertCheckpointActionResumeResponse
-- A suspension takes one response: a second inserts nothing and returns no
-- row.
INSERT INTO
    checkpoint_action_resume_response(checkpoint_id, action_id, seq, response, is_error, created_at)
VALUES
    (:checkpoint_id, :action_id, :seq, :response, :is_error, NOW())
ON CONFLICT (checkpoint_id, action_id, seq) DO NOTHING
RETURNING *;

-- name: findCheckpointActionResumeResponses
SELECT * FROM checkpoint_action_resume_response WHERE checkpoint_id = :checkpoint_id ORDER BY action_id, seq;
