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
    NOW()
) RETURNING *;

-- name: FindByTraceMessageID
SELECT 
    *
FROM
    trace_model
WHERE 
    trace_message_id = :trace_message_id;