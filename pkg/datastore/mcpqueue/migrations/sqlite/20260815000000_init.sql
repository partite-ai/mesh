-- +goose Up

CREATE TABLE mcp_queue_request (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    request_type             INTEGER NOT NULL,
    connection_id            TEXT NOT NULL,
    request_id               TEXT,
    status                   INTEGER NOT NULL,
    message                  TEXT,
    response                 TEXT,
    redeliver_at             TIMESTAMP,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    response_correlation_key TEXT
);

CREATE UNIQUE INDEX idx_mcp_queue_request_connection_request_id ON mcp_queue_request (connection_id, request_id);
CREATE INDEX idx_mcp_queue_request_connection_status ON mcp_queue_request (connection_id, status, id);

CREATE TABLE mcp_inbound_request (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    connection_id   TEXT NOT NULL,
    session_id      TEXT NOT NULL,
    message         TEXT,
    created_at      TIMESTAMP NOT NULL
);

CREATE INDEX idx_mcp_inbound_request_connection_id_session_id_created_at ON mcp_inbound_request (connection_id, session_id, created_at);

-- +goose Down
DROP TABLE IF EXISTS mcp_inbound_request;
DROP TABLE IF EXISTS mcp_queue_request;
