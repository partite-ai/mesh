-- +goose Up
CREATE TABLE IF NOT EXISTS mcp_connection_subscription (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    connection_id INTEGER NOT NULL REFERENCES mcp_connection (id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    criteria      TEXT NOT NULL DEFAULT '[]',
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMP NOT NULL,
    updated_at    TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_mcp_connection_subscription_connection ON mcp_connection_subscription (connection_id, position, id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_connection_subscription_name ON mcp_connection_subscription (connection_id, name);

CREATE TABLE IF NOT EXISTS mcp_connection_tunnel_key (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    subscription_id INTEGER NOT NULL REFERENCES mcp_connection_subscription (id) ON DELETE CASCADE,
    connection_id   INTEGER NOT NULL REFERENCES mcp_connection (id) ON DELETE CASCADE,
    label           TEXT NOT NULL,
    kid             TEXT NOT NULL,
    secret_hash     BLOB NOT NULL,
    expires_at      TIMESTAMP,
    revoked_at      TIMESTAMP,
    last_used_at    TIMESTAMP,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_connection_tunnel_key_kid ON mcp_connection_tunnel_key (kid);
CREATE INDEX IF NOT EXISTS idx_mcp_connection_tunnel_key_subscription ON mcp_connection_tunnel_key (subscription_id, id);

-- Every existing server-initiated connection gets one subscription accepting
-- every conversation, so it keeps behaving as it did before routing existed.
INSERT INTO mcp_connection_subscription (connection_id, name, criteria, position, created_at, updated_at)
SELECT id, 'default', '[]', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM mcp_connection
WHERE transport = 'server_initiated_http';

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_connection_tunnel_key_subscription;
DROP INDEX IF EXISTS idx_mcp_connection_tunnel_key_kid;
DROP TABLE IF EXISTS mcp_connection_tunnel_key;
DROP INDEX IF EXISTS idx_mcp_connection_subscription_name;
DROP INDEX IF EXISTS idx_mcp_connection_subscription_connection;
DROP TABLE IF EXISTS mcp_connection_subscription;
