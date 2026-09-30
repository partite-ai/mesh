-- +goose Up

-- Provider-originated messages were addressed to a mesh session, and the tunnel
-- has no sessions any more. The one message mesh acted on was
-- notifications/tools/list_changed, which is a property of the provider rather
-- than of one conversation, so a relay re-declares instead and the subscription's
-- tool cache is what changes.
--
-- Nothing durable is lost. A row here was a notification waiting for a live
-- session to pick it up, so anything left is for a session that has gone.
DROP INDEX IF EXISTS idx_mcp_inbound_request_connection_id_session_id_created_at;
DROP TABLE IF EXISTS mcp_inbound_request;

-- +goose Down

CREATE TABLE IF NOT EXISTS mcp_inbound_request (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    connection_id   TEXT NOT NULL,
    session_id      TEXT NOT NULL,
    message         TEXT,
    created_at      TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_mcp_inbound_request_connection_id_session_id_created_at ON mcp_inbound_request (connection_id, session_id, created_at);
