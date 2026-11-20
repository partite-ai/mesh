-- name: ClaimWorkspacePendingDeletes
-- Selects up to :limit pending deletes that have either never been
-- attempted or were last attempted before :retry_after, and have been
-- attempted fewer than :max_attempts times. A row that has reached
-- :max_attempts stays for an operator and is never claimed again, so it
-- can't take a place in every batch. The worker runs each in its own
-- short tx; failure paths update attempts + last_error, success deletes
-- the row.
SELECT id, workspace_id, scope, enqueued_at, last_attempt_at, attempts, last_error
FROM workspace_pending_delete
WHERE (last_attempt_at IS NULL OR last_attempt_at < :retry_after)
AND attempts < :max_attempts
ORDER BY id
LIMIT :limit;

-- name: DeleteWorkspacePendingDelete
DELETE FROM workspace_pending_delete WHERE id = :id;

-- name: MarkWorkspacePendingDeleteFailed
UPDATE workspace_pending_delete
SET attempts = attempts + 1,
    last_attempt_at = NOW(),
    last_error = :last_error
WHERE id = :id;
