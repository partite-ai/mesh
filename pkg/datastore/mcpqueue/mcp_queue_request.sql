-- name: CreateMcpQueueRequest
INSERT INTO mcp_queue_request (
    request_type,
    connection_id,
    request_id,
    status,
    message,
    response_correlation_key,
    created_at,
    updated_at
) VALUES (
    :request_type,
    :connection_id,
    :request_id,
    :status,
    :message,
    :response_correlation_key,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateMcpQueueRequestRedeliverAt
UPDATE mcp_queue_request
SET redeliver_at = :redeliver_at,
    updated_at = NOW()
WHERE connection_id = :connection_id
AND request_id = :request_id;

-- name: DeliverMcpQueueRequestForConnection
WITH selected_request AS (
    SELECT id FROM mcp_queue_request
    WHERE connection_id = :connection_id
    AND status = 0
    ORDER BY id ASC
    LIMIT 1
)
UPDATE mcp_queue_request
SET status = 1,
    redeliver_at = :redeliver_at,
    updated_at = NOW()
WHERE id = (SELECT id FROM selected_request)
RETURNING mcp_queue_request.request_type, 
          mcp_queue_request.message;

-- name: DeliverMcpQueueResponseForConnectionRequestID
UPDATE mcp_queue_request
SET status = CASE WHEN response_correlation_key IS NOT NULL THEN 3 ELSE 2 END,
    response = :response,
    updated_at = NOW()
WHERE connection_id = :connection_id
AND request_id = :request_id;

-- name: GetIDForConnectionRequest
SELECT id
FROM mcp_queue_request
WHERE connection_id = :connection_id
AND request_id = :request_id;

-- name: GetQueueRequestResponse
SELECT 
    response,
    response_correlation_key
FROM mcp_queue_request
WHERE connection_id = :connection_id
AND request_id = :request_id
AND status = 2;

-- name: DeliverAsyncResponse
WITH selected_request AS (
    SELECT id FROM mcp_queue_request
    WHERE status = 3
    AND response_correlation_key IS NOT NULL
    ORDER BY id ASC
    LIMIT 1
)
UPDATE mcp_queue_request
SET status = 2
WHERE id = (SELECT id FROM selected_request)
RETURNING mcp_queue_request.response, 
          mcp_queue_request.response_correlation_key;