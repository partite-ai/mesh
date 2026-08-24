-- name: EnqueueWorkspacePendingDelete
INSERT INTO workspace_pending_delete (
    workspace_id,
    scope,
    enqueued_at
) VALUES (
    :workspace_id,
    :scope,
    NOW()
);

-- name: ClaimWorkspacePendingDeletes
-- Selects up to :limit pending deletes that have either never been
-- attempted or were last attempted before :retry_after. The worker
-- runs each in its own short tx; failure paths update attempts +
-- last_error, success deletes the row.
SELECT id, workspace_id, scope, enqueued_at, last_attempt_at, attempts, last_error
FROM workspace_pending_delete
WHERE last_attempt_at IS NULL OR last_attempt_at < :retry_after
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
