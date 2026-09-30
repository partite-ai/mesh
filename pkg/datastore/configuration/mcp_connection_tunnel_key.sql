-- name: CreateMcpConnectionTunnelKey
-- subscription_id may be null: the key then exists, its secret is returned, and it
-- authenticates nothing until a subscription takes it.
INSERT INTO mcp_connection_tunnel_key (
    subscription_id,
    label,
    kid,
    secret_hash,
    expires_at,
    created_at,
    updated_at
) VALUES (
    :subscription_id,
    :label,
    :kid,
    :secret_hash,
    :expires_at,
    NOW(),
    NOW()
) RETURNING *;

-- name: AttachMcpConnectionTunnelKey
-- Claims an unattached key. The null condition means a key cannot be moved from
-- one subscription to another, only claimed once.
UPDATE mcp_connection_tunnel_key
SET subscription_id = :subscription_id,
    updated_at = NOW()
WHERE id = :id
AND subscription_id IS NULL
RETURNING mcp_connection_tunnel_key.id;

-- name: DeleteUnattachedMcpConnectionTunnelKeys
DELETE FROM mcp_connection_tunnel_key
WHERE subscription_id IS NULL
AND created_at < :created_before;

-- name: FindMcpConnectionTunnelKeys
SELECT *
FROM mcp_connection_tunnel_key
WHERE subscription_id = :subscription_id
ORDER BY id ASC;

-- name: GetMcpConnectionTunnelKey
SELECT *
FROM mcp_connection_tunnel_key
WHERE id = :id;

-- name: LocateMcpConnectionTunnelKey
-- Reads a key by its kid, attached or not.
--
-- Resolving a credential is GetMcpConnectionTunnelKeyByKid, whose join is what makes
-- an unattached key authenticate nothing. This is the plain lookup, for a caller that
-- has to find the key's row before it is in a position to resolve it. It verifies no
-- secret and so grants nothing on its own.
SELECT *
FROM mcp_connection_tunnel_key
WHERE kid = :kid;

-- name: GetMcpConnectionTunnelKeyByKid
-- The join is what makes an unattached key authenticate nothing: it has no
-- subscription, so there is no row to return. The connection comes from the
-- subscription rather than being copied onto the key.
SELECT
    mcp_connection_tunnel_key.id AS id,
    mcp_connection_subscription.connection_id AS connection_id,
    mcp_connection_tunnel_key.subscription_id AS subscription_id,
    mcp_connection_tunnel_key.label AS label,
    mcp_connection_tunnel_key.secret_hash AS secret_hash,
    mcp_connection_tunnel_key.expires_at AS expires_at,
    mcp_connection_tunnel_key.revoked_at AS revoked_at
FROM mcp_connection_tunnel_key
INNER JOIN mcp_connection_subscription
    ON mcp_connection_subscription.id = mcp_connection_tunnel_key.subscription_id
WHERE mcp_connection_tunnel_key.kid = :kid;

-- name: RevokeMcpConnectionTunnelKey
UPDATE mcp_connection_tunnel_key
SET revoked_at = :revoked_at,
    updated_at = NOW()
WHERE id = :id
AND revoked_at IS NULL;

-- name: TouchMcpConnectionTunnelKey
UPDATE mcp_connection_tunnel_key
SET last_used_at = :last_used_at
WHERE id = :id;
