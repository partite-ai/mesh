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

-- name: FetchRootHopsByTraceRequestIDs
SELECT 
    *
FROM 
    trace_hop
WHERE 
    trace_request_id IN (:trace_request_ids!)
AND 
    parent_id IS NULL;

-- name: FetchInputHopIDsByTraceRequestIDs
SELECT
	input_hop.id
FROM
	trace_hop AS input_hop
JOIN 
	trace_hop AS root_hop ON input_hop.parent_id = root_hop.id
WHERE
	root_hop.parent_id is null
AND 
	root_hop.trace_request_id IN (:trace_request_ids!);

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