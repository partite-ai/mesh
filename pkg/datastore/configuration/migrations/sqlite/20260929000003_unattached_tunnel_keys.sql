-- +goose Up

-- A key can exist before it belongs to a subscription, so its secret can be shown
-- at the moment it is asked for rather than after a save.
--
-- An unattached key authenticates nothing: resolution joins to the subscription,
-- so a key with none matches no row. That is structural rather than a check that
-- could be forgotten.
--
-- connection_id goes with it. It was a copy of the subscription's connection, and
-- an unattached key has neither; joining gives the same answer with no way for the
-- two to disagree.
CREATE TABLE mcp_connection_tunnel_key_new (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    subscription_id INTEGER REFERENCES mcp_connection_subscription (id) ON DELETE CASCADE,
    label           TEXT NOT NULL,
    kid             TEXT NOT NULL,
    secret_hash     BLOB NOT NULL,
    expires_at      TIMESTAMP,
    revoked_at      TIMESTAMP,
    last_used_at    TIMESTAMP,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

INSERT INTO mcp_connection_tunnel_key_new (
    id, subscription_id, label, kid, secret_hash, expires_at, revoked_at, last_used_at, created_at, updated_at
)
SELECT id, subscription_id, label, kid, secret_hash, expires_at, revoked_at, last_used_at, created_at, updated_at
FROM mcp_connection_tunnel_key;

DROP TABLE mcp_connection_tunnel_key;
ALTER TABLE mcp_connection_tunnel_key_new RENAME TO mcp_connection_tunnel_key;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_connection_tunnel_key_kid ON mcp_connection_tunnel_key (kid);
CREATE INDEX IF NOT EXISTS idx_mcp_connection_tunnel_key_subscription ON mcp_connection_tunnel_key (subscription_id, id);

-- Finds keys nothing has claimed, for the cleanup that discards them.
CREATE INDEX IF NOT EXISTS idx_mcp_connection_tunnel_key_unattached ON mcp_connection_tunnel_key (created_at)
WHERE subscription_id IS NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_connection_tunnel_key_unattached;
DROP INDEX IF EXISTS idx_mcp_connection_tunnel_key_subscription;
DROP INDEX IF EXISTS idx_mcp_connection_tunnel_key_kid;
DROP TABLE IF EXISTS mcp_connection_tunnel_key;
