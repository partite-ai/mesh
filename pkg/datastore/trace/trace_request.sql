-- name: CreateTraceRequest
INSERT INTO trace_request (
    trace_id,
    conversation_request_id,
    created_at,
    status
)
VALUES (
    :trace_id,
    :conversation_request_id,
    :created_at,
    'active'
) RETURNING *;

-- name: SetTraceRequestStatus
UPDATE trace_request
SET status = :status, status_data = :status_data
WHERE conversation_request_id = :conversation_request_id;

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

-- name: FindTraceRequestsByConversationRequestIDs
SELECT 
    r.conversation_request_id, t.conversation_id,
    r.id AS trace_request_id, 
    s.mesh_id, 
    s.mesh_version_id, 
    s.mesh_version_ordinal
FROM 
    trace_request r 
JOIN 
    trace t ON t.id = r.trace_id
JOIN 
    trace_snapshot s ON s.id = t.snapshot_id
WHERE 
    r.conversation_request_id IN (:request_ids!);