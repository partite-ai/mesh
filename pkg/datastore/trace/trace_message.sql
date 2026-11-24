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
    :created_at
) RETURNING *;

-- name: FindByID
SELECT * FROM trace_message WHERE id = :id;

-- name: FindByHopID
SELECT 
    *
FROM 
    trace_message
WHERE 
    hop_id = :hop_id
ORDER BY 
    id ASC;

-- name: FindByTraceID
-- Every message of every hop of a trace.
SELECT m.*
FROM trace_message m
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE r.trace_id = :trace_id
ORDER BY m.id ASC;

-- name: FindByTraceRequestID
SELECT m.* FROM trace_message m
JOIN trace_hop h ON h.id = m.hop_id
WHERE h.trace_request_id = :trace_request_id
ORDER BY m.id ASC;
