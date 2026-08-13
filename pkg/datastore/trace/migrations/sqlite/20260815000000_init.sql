-- +goose Up

CREATE TABLE trace_snapshot (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    name                    TEXT NOT NULL,
    description             TEXT,
    mesh_id                 INTEGER NOT NULL,
    mesh_version_id         INTEGER NOT NULL,
    mesh_version_ordinal    INTEGER NOT NULL,
    mesh_config             TEXT NOT NULL,
    hash                    TEXT NOT NULL,
    created_at              TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_trace_snapshot_hash ON trace_snapshot (hash);

CREATE TABLE trace (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id     TEXT NOT NULL,
    snapshot_id         INTEGER NOT NULL,
    created_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (snapshot_id) REFERENCES trace_snapshot(id)
);

CREATE UNIQUE INDEX idx_trace_conversation_id ON trace (conversation_id);
CREATE INDEX idx_trace_created_at ON trace (created_at);

CREATE VIRTUAL TABLE trace_search USING fts5(conversation_id, mesh_name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_trace_search_insert AFTER INSERT ON trace
BEGIN
    INSERT INTO trace_search (rowid, conversation_id, mesh_name)
    SELECT
        id,
        conversation_id,
        (SELECT name FROM trace_snapshot WHERE id = NEW.snapshot_id)
    FROM
        trace
    WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_trace_search_delete AFTER DELETE ON trace
BEGIN
    DELETE FROM trace_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE trace_request (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    trace_id                INTEGER NOT NULL,
    conversation_request_id TEXT NOT NULL,
    created_at              TIMESTAMP NOT NULL,
    FOREIGN KEY (trace_id) REFERENCES trace(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_trace_conversation_request_id ON trace_request (trace_id, conversation_request_id);

CREATE TABLE trace_hop (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id               INTEGER,
    trace_request_id        INTEGER NOT NULL,
    link_id                 TEXT NOT NULL,
    action_id               TEXT NOT NULL,
    created_at              TIMESTAMP NOT NULL,
    FOREIGN KEY (trace_request_id) REFERENCES trace_request(id) ON DELETE CASCADE,
    FOREIGN KEY (parent_id) REFERENCES trace_hop(id) ON DELETE CASCADE
);

CREATE INDEX idx_trace_hop_request_id ON trace_hop (trace_request_id);

CREATE TABLE trace_hop_checkpoint (
    hop_id                  INTEGER NOT NULL,
    checkpoint_id           TEXT NOT NULL,
    created_at              TIMESTAMP NOT NULL,
    PRIMARY KEY (hop_id, checkpoint_id),
    FOREIGN KEY (hop_id) REFERENCES trace_hop(id) ON DELETE CASCADE
);

CREATE INDEX idx_trace_hop_checkpoint_id ON trace_hop_checkpoint(checkpoint_id);

CREATE TABLE trace_message (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    hop_id              INTEGER NOT NULL,
    message_role        TEXT NOT NULL CHECK (message_role IN ('USER', 'AGENT')),
    message_parts       TEXT NOT NULL,
    is_error            INTEGER NOT NULL,
    error_message       TEXT,
    created_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (hop_id) REFERENCES trace_hop(id) ON DELETE CASCADE
);

CREATE TABLE trace_model (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    trace_message_id    INTEGER NOT NULL,
    provider_type       INTEGER NOT NULL,
    time_start          TIMESTAMP NOT NULL,
    time_end            TIMESTAMP NOT NULL,
    tokens_in           INTEGER,
    tokens_out          INTEGER,
    model_name          TEXT,
    config              TEXT,
    usage               TEXT,
    created_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (trace_message_id) REFERENCES trace_message(id) ON DELETE CASCADE
);

CREATE INDEX idx_trace_model_message_id ON trace_model (trace_message_id);

-- +goose Down
DROP TABLE IF EXISTS trace_model;
DROP TABLE IF EXISTS trace_message;
DROP TABLE IF EXISTS trace_hop_checkpoint;
DROP TABLE IF EXISTS trace_hop;
DROP TABLE IF EXISTS trace_request;
DROP TABLE IF EXISTS trace_search;
DROP TABLE IF EXISTS trace;
DROP TABLE IF EXISTS trace_snapshot;
