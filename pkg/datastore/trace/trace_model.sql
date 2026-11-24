-- name: CreateTraceModel
INSERT INTO trace_model (
    trace_message_id,
    time_start,
    time_end,
    provider_type,
    tokens_in,
    tokens_out,
    model_name,
    config,
    usage,
    tokens_total,
    tokens_uncached_in,
    tokens_cache_read,
    tokens_cache_write,
    tokens_reasoning,
    cost_total,
    metadata,
    cost_breakdown,
    created_at
)
VALUES (
    :trace_message_id,
    :time_start,
    :time_end,
    :provider_type,
    :tokens_in,
    :tokens_out,
    :model_name,
    :config,
    :usage,
    :tokens_total,
    :tokens_uncached_in,
    :tokens_cache_read,
    :tokens_cache_write,
    :tokens_reasoning,
    :cost_total,
    :metadata,
    :cost_breakdown,
    :created_at
) RETURNING *;

-- name: FindByID
SELECT * FROM trace_model WHERE id = :id;

-- name: FindByTraceMessageID
SELECT 
    *
FROM
    trace_model
WHERE 
    trace_message_id = :trace_message_id;

-- name: FindByTraceID
-- The model trace of every message of a trace that has one.
SELECT mt.*
FROM trace_model mt
JOIN trace_message m ON m.id = mt.trace_message_id
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE r.trace_id = :trace_id;

-- name: FindByTraceRequestID
SELECT mt.* FROM trace_model mt
JOIN trace_message m ON m.id = mt.trace_message_id
JOIN trace_hop h ON h.id = m.hop_id
WHERE h.trace_request_id = :trace_request_id
  AND mt.id = (SELECT MAX(mt2.id) FROM trace_model mt2 WHERE mt2.trace_message_id = m.id)
ORDER BY mt.id ASC;

-- name: FindByHopID
SELECT mt.*
FROM trace_model mt
JOIN trace_message m ON m.id = mt.trace_message_id
WHERE m.hop_id = :hop_id;
