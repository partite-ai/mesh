-- name: CreateTraceRequest
INSERT INTO trace_request (
    trace_id,
    conversation_request_id,
    created_at
)
VALUES (
    :trace_id,
    :conversation_request_id,
    NOW()
) RETURNING *;

-- name: FindByConversationRequestID
SELECT 
    *
FROM 
    trace_request
WHERE 
    conversation_request_id = :conversation_request_id;

-- name: FindByTraceID
SELECT 
    *
FROM
    trace_request
WHERE 
    trace_id = :trace_id
order by 
    id ASC;

-- name: FindByID
SELECT 
    *
FROM
    trace_request
WHERE 
    id = :id;