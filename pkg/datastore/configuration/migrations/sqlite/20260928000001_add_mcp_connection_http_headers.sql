-- +goose Up

-- Headers sent on every request an HTTP MCP connection makes, alongside whatever
-- its authentication adds. Stored as configuration rather than as credentials,
-- like the stdio transport's arguments and environment, so a client can read
-- back what is set.
ALTER TABLE mcp_connection_http_settings ADD COLUMN headers TEXT NOT NULL DEFAULT '[]';

-- +goose Down

ALTER TABLE mcp_connection_http_settings DROP COLUMN headers;
