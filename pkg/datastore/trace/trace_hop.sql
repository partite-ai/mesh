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
    :created_at
) RETURNING *;

-- name: FindByTraceRequestID
SELECT 
    *
FROM 
    trace_hop
WHERE 
    trace_request_id = :trace_request_id
ORDER BY id ASC;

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

-- name: FetchRootHopsByTraceRequestIDs
SELECT 
    *
FROM 
    trace_hop
WHERE 
    trace_request_id IN (:trace_request_ids!)
AND 
    parent_id IS NULL;

-- name: FindInputHopID
SELECT 
    link_id
FROM
    trace_hop
WHERE
    parent_id = (
        SELECT 
            id 
        FROM 
            trace_hop 
        WHERE
            trace_request_id = :trace_request_id AND
            parent_id IS NULL
    );

-- name: FindByTraceID
-- Every hop of every request of a trace.
SELECT h.*
FROM trace_hop h
JOIN trace_request r ON r.id = h.trace_request_id
WHERE r.trace_id = :trace_id
ORDER BY h.id ASC;
