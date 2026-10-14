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
    NOW()
) RETURNING *;

-- name: FindByTraceMessageID
SELECT 
    *
FROM
    trace_model
WHERE 
    trace_message_id = :trace_message_id;