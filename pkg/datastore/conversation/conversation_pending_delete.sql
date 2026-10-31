-- name: EnqueueConversationPendingDelete
INSERT INTO conversation_pending_delete (
    conversation_id,
    enqueued_at
) VALUES (
    :conversation_id,
    NOW()
);

-- name: ClaimConversationPendingDeletes
-- Selects up to :limit pending deletes that were never attempted or were last
-- attempted before :retry_after. A delete that failed :max_attempts times is
-- left for an operator.
SELECT id, conversation_id, enqueued_at, last_attempt_at, attempts, last_error
FROM conversation_pending_delete
WHERE (last_attempt_at IS NULL OR last_attempt_at < :retry_after)
AND attempts < :max_attempts
ORDER BY id
LIMIT :limit;

-- name: DeleteConversationPendingDelete
DELETE FROM conversation_pending_delete WHERE id = :id;

-- name: MarkConversationPendingDeleteFailed
UPDATE conversation_pending_delete
SET attempts = attempts + 1,
    last_attempt_at = NOW(),
    last_error = :last_error
WHERE id = :id;
