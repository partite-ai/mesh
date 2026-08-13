-- name: CreateTraceHopCheckpoint
INSERT INTO trace_hop_checkpoint (
    hop_id,
    checkpoint_id,
    created_at
)
VALUES (
    :hop_id,
    :checkpoint_id,
    NOW()
) RETURNING *;

-- name: FindHopByCheckpoint
SELECT
    *
FROM
    trace_hop_checkpoint
WHERE
    checkpoint_id = :checkpoint_id;