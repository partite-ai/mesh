-- name: CreateTraceMessage
INSERT INTO trace_message (
    hop_id,
    message_role,
    message_parts,
    is_error,
    error_message,
    created_at
)
VALUES (
    :hop_id,
    :message_role,
    :message_parts,
    :is_error,
    :error_message, 
    NOW()
) RETURNING *;

-- name: FindByHopID
SELECT 
    *
FROM 
    trace_message
WHERE 
    hop_id = :hop_id
ORDER BY 
    id ASC;
