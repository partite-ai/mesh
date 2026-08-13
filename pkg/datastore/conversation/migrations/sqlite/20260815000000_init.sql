-- +goose Up

CREATE TABLE conversation (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_id         TEXT NOT NULL,
    mesh_version_id TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

CREATE TABLE conversation_request (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    request         TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,
    status          INTEGER,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE TABLE conversation_request_output (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    request_id      INTEGER NOT NULL,
    item_type       TEXT NOT NULL,
    data            TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    resume_token    TEXT,
    in_reply_to     TEXT REFERENCES conversation_request_output(id) ON DELETE CASCADE,

    FOREIGN KEY (request_id) REFERENCES conversation_request (id) ON DELETE CASCADE
);

CREATE INDEX idx_conversation_request_output_request_id ON conversation_request_output (request_id);
CREATE UNIQUE INDEX idx_conversation_request_output_in_reply_to ON conversation_request_output(request_id, in_reply_to);

CREATE TABLE conversation_artifact (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id     INTEGER NOT NULL,
    handle_id           TEXT NOT NULL,
    url                 TEXT NOT NULL,
    mime_type           TEXT,
    prompt_instructions TEXT,
    metadata            TEXT,
    operations          TEXT,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_conversation_artifact_handle_id ON conversation_artifact (handle_id);
CREATE UNIQUE INDEX idx_conversation_artifact_conversation_id_url ON conversation_artifact (conversation_id, url);

CREATE TABLE memory_value (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    scope           INTEGER NOT NULL,
    key             TEXT NOT NULL,
    value           TEXT,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_memory_value_conversation ON memory_value (conversation_id, scope, key);

CREATE TABLE checkpoint (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id     INTEGER NOT NULL,
    node_id             TEXT NOT NULL,
    node_state          TEXT NOT NULL,
    response_links      TEXT,
    created_at          TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE TABLE checkpoint_action (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    checkpoint_id   INTEGER NOT NULL,
    action_id       TEXT NOT NULL,
    status          TEXT NOT NULL,
    action_type     TEXT NOT NULL,
    target          TEXT NOT NULL,
    input           TEXT NOT NULL,
    results         TEXT,
    is_error        INTEGER NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (checkpoint_id) REFERENCES checkpoint (id) ON DELETE CASCADE
);

CREATE TABLE conversation_task (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    tool_id         TEXT NOT NULL,
    input           TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE INDEX idx_conversation_task_conversation_id ON conversation_task (conversation_id);

CREATE TABLE conversation_asset (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    size            INTEGER NOT NULL,
    filename        TEXT NOT NULL,
    expose_to_model INTEGER NOT NULL,
    data            BLOB NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    content_type    TEXT
);

CREATE TABLE conversation_attachment (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    attachment_id   TEXT NOT NULL,
    data            TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_conversation_attachment_conversation_id_attachment_id ON conversation_attachment (conversation_id, attachment_id);

CREATE TABLE conversation_request_attachment (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    request_id      INTEGER NOT NULL,
    attachment_id   TEXT NOT NULL,
    data            TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (request_id) REFERENCES conversation_request (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_conversation_request_attachment_request_id_attachment_id ON conversation_request_attachment (request_id, attachment_id);

CREATE TABLE particle_kv (
    namespace   TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    updated_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (namespace, key)
);

CREATE INDEX idx_particle_kv_namespace_prefix ON particle_kv (namespace, key);

-- +goose Down
DROP TABLE IF EXISTS particle_kv;
DROP TABLE IF EXISTS conversation_request_attachment;
DROP TABLE IF EXISTS conversation_attachment;
DROP TABLE IF EXISTS conversation_asset;
DROP TABLE IF EXISTS conversation_task;
DROP TABLE IF EXISTS checkpoint_action;
DROP TABLE IF EXISTS checkpoint;
DROP TABLE IF EXISTS memory_value;
DROP TABLE IF EXISTS conversation_artifact;
DROP TABLE IF EXISTS conversation_request_output;
DROP TABLE IF EXISTS conversation_request;
DROP TABLE IF EXISTS conversation;
