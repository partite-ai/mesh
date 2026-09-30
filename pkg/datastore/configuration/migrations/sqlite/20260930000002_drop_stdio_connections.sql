-- +goose Up

-- Mesh no longer runs MCP servers itself: a local server runs behind a relay and
-- is reached through a tunnel connection. A stored stdio connection can only fail,
-- so it goes rather than sitting there looking configured.
--
-- The settings row goes with the connection through its foreign key, along with
-- everything else that hangs off one.
DELETE FROM mcp_connection WHERE transport = 'stdio';

-- The trigger clears a connection's old settings when its transport changes, and
-- it names a table that is about to be gone.
DROP TRIGGER IF EXISTS update_mcp_connection_clear_transport;

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS update_mcp_connection_clear_transport BEFORE UPDATE ON mcp_connection
WHEN NEW.transport <> OLD.transport
BEGIN
  DELETE FROM mcp_connection_http_settings WHERE connection_id = OLD.id;
END;
-- +goose StatementEnd

DROP TABLE IF EXISTS mcp_connection_stdio_settings;

-- +goose Down

CREATE TABLE IF NOT EXISTS mcp_connection_stdio_settings (
  connection_id          INTEGER PRIMARY KEY,
  command                TEXT NOT NULL,
  arguments              TEXT NOT NULL,
  environment            TEXT NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

DROP TRIGGER IF EXISTS update_mcp_connection_clear_transport;

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS update_mcp_connection_clear_transport BEFORE UPDATE ON mcp_connection
WHEN NEW.transport <> OLD.transport
BEGIN
  DELETE FROM mcp_connection_http_settings WHERE connection_id = OLD.id;
  DELETE FROM mcp_connection_stdio_settings WHERE connection_id = OLD.id;
END;
-- +goose StatementEnd
