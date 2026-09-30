-- +goose Up

-- Subscriptions do not rank against each other: a conversation eligible for
-- several is served by whichever relay polls first. A position implied a
-- precedence that does not exist, so it goes; the list is ordered by id, which is
-- creation order and stable.
DROP INDEX IF EXISTS idx_mcp_connection_subscription_connection;
ALTER TABLE mcp_connection_subscription DROP COLUMN position;
CREATE INDEX IF NOT EXISTS idx_mcp_connection_subscription_connection ON mcp_connection_subscription (connection_id, id);

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_connection_subscription_connection;
ALTER TABLE mcp_connection_subscription ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_mcp_connection_subscription_connection ON mcp_connection_subscription (connection_id, position, id);
