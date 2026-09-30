-- name: CreateMcpConnectionSubscription
INSERT INTO mcp_connection_subscription (
    connection_id,
    name,
    criteria,
    created_at,
    updated_at
) VALUES (
    :connection_id,
    :name,
    :criteria,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateMcpConnectionSubscription
UPDATE mcp_connection_subscription
SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :criteria.IsSet
    , criteria = :criteria
    --endwhen
WHERE id = :id;

-- name: DeleteMcpConnectionSubscription
DELETE FROM mcp_connection_subscription
WHERE id = :id;

-- name: GetMcpConnectionSubscription
SELECT *
FROM mcp_connection_subscription
WHERE id = :id;

-- name: FindMcpConnectionSubscriptions
SELECT *
FROM mcp_connection_subscription
WHERE connection_id = :connection_id
ORDER BY id ASC;
