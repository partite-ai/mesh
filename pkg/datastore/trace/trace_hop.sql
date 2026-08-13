-- name: CreateTraceHop
INSERT INTO trace_hop (
    link_id,
    trace_request_id,
    parent_id,
    action_id,
    created_at
)
VALUES (
    :link_id,
    :trace_request_id,
    :parent_id,
    :action_id,
    NOW()
) RETURNING *;

-- name: FindByTraceRequestID
SELECT 
    *
FROM 
    trace_hop
WHERE 
    trace_request_id = :trace_request_id;

-- name: FindByParentID
SELECT 
    *
FROM 
    trace_hop
WHERE 
    parent_id = :parent_id;

-- name: FindByID
SELECT 
    *
FROM 
    trace_hop
WHERE 
    id = :id;

-- name: FindRootHopByTraceRequestID
SELECT 
    *
FROM 
    trace_hop
WHERE 
    trace_request_id = :trace_request_id AND
    parent_id IS NULL;