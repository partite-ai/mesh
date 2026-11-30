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

-- name: FindRequestPage
SELECT * FROM trace_request
WHERE trace_id = :trace_id
--when :after_id.IsSet
  AND id > :after_id
--endwhen
ORDER BY id ASC
LIMIT :limit;

-- name: CountRequests
SELECT COUNT(*) FROM trace_request WHERE trace_id = :trace_id;

-- name: CountRequestsBefore
SELECT COUNT(*) FROM trace_request WHERE trace_id = :trace_id AND id < :request_id;

-- name: FindRequestByIndex
SELECT * FROM trace_request WHERE trace_id = :trace_id ORDER BY id ASC LIMIT 1 OFFSET :request_index;

-- name: FindRequestByScopedConversationID
SELECT * FROM trace_request WHERE trace_id = :trace_id AND conversation_request_id = :conversation_request_id;

-- name: FindRequestDurations
SELECT r.id AS request_id, r.created_at, MAX(m.created_at) AS latest_message_at
FROM trace_request r
LEFT JOIN trace_hop h ON h.trace_request_id = r.id
LEFT JOIN trace_message m ON m.hop_id = h.id
WHERE r.trace_id = :trace_id AND r.id IN (:request_ids!)
GROUP BY r.id, r.created_at;

-- name: FindRequestCosts
SELECT r.id AS request_id,
       SUM(CASE WHEN mt.cost_total >= -1.7976931348623157e308
                     AND mt.cost_total <= 1.7976931348623157e308
                THEN mt.cost_total ELSE NULL END) AS cost_total,
       SUM(mt.tokens_in) AS tokens_in, SUM(mt.tokens_out) AS tokens_out,
       SUM(mt.tokens_total) AS tokens_total, SUM(mt.tokens_uncached_in) AS tokens_uncached_in,
       SUM(mt.tokens_cache_read) AS tokens_cache_read, SUM(mt.tokens_cache_write) AS tokens_cache_write,
       SUM(mt.tokens_reasoning) AS tokens_reasoning
FROM trace_request r
LEFT JOIN trace_hop h ON h.trace_request_id = r.id
LEFT JOIN trace_message m ON m.hop_id = h.id
LEFT JOIN trace_model mt ON mt.id = (
  SELECT MAX(mt2.id) FROM trace_model mt2 WHERE mt2.trace_message_id = m.id
)
WHERE r.trace_id = :trace_id AND r.id IN (:request_ids!)
GROUP BY r.id;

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
