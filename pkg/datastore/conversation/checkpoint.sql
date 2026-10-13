-- name: CreateCheckpoint
-- A checkpoint has at most one child: a second step from the same parent
-- inserts nothing and returns no row.
INSERT INTO
    checkpoint(conversation_id, request_id, node_id, response_links, parent_id, entry_id, depth, final, failure_error, failure_retry_at, failure_attempt, created_at)
VALUES
    (:conversation_id, :request_id, :node_id, :response_links, :parent_id, :entry_id, :depth, :final, :failure_error, :failure_retry_at, :failure_attempt, NOW())
ON CONFLICT (parent_id) DO NOTHING
RETURNING *;

-- name: FindCheckpoint
SELECT
    *
FROM
    checkpoint
WHERE
    id = :checkpoint_id
    AND conversation_id = :conversation_id;

-- name: countChildren
SELECT COUNT(*) FROM checkpoint WHERE parent_id = :checkpoint_id;

-- name: findHistory
-- The parts of a node entry up to a depth: the chain from the entry checkpoint
-- is the only one in the entry, since a checkpoint has at most one child.
SELECT
    p.part AS part
FROM
    checkpoint c
    JOIN checkpoint_part p ON p.checkpoint_id = c.id
WHERE
    (c.id = :entry_id OR c.entry_id = :entry_id)
    AND c.depth <= :depth
ORDER BY
    c.depth, p.idx;

-- name: countSteps
-- The steps a request has taken that did not fail: every checkpoint but the
-- entry checkpoints and the failures.
SELECT COUNT(*) FROM checkpoint WHERE request_id = :request_id AND parent_id IS NOT NULL AND failure_error IS NULL;
