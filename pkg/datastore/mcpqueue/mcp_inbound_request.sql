-- name: CreateMcpInboundRequest
INSERT INTO mcp_inbound_request (
    connection_id,
    session_id,
    message,
    created_at
) VALUES (
    :connection_id,
    :session_id,
    :message,
    NOW()
) RETURNING *;


-- name: DeliverMcpInboundRequestForConnection
WITH selected_request AS (
    SELECT id FROM mcp_inbound_request
    WHERE connection_id = :connection_id AND session_id = :session_id
    ORDER BY created_at ASC
    LIMIT 1
)
DELETE FROM mcp_inbound_request
WHERE id = (SELECT id FROM selected_request)
RETURNING mcp_inbound_request.message;