-- +goose Up

-- Artifacts become MCP resources. Nothing stored as an artifact carries over:
-- the old rows hold operation schemas, which tools now declare themselves.
DROP INDEX IF EXISTS idx_conversation_artifact_handle_id;
DROP INDEX IF EXISTS idx_conversation_artifact_conversation_id_url;
DROP TABLE IF EXISTS conversation_artifact;

-- A resource in a conversation. A row never changes once written, since the
-- agent's prompt shows it.
CREATE TABLE IF NOT EXISTS conversation_resource (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    handle          TEXT NOT NULL,
    source          TEXT NOT NULL,
    uri             TEXT NOT NULL,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL,
    mime_type       TEXT NOT NULL,
    meta            TEXT,
    created_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (conversation_id) REFERENCES conversation (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_resource_handle ON conversation_resource (conversation_id, handle);
CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_resource_uri ON conversation_resource (conversation_id, source, uri);

-- The number of the resource a conversation took in last, from which the next
-- handle is made: r1, r2, and on.
ALTER TABLE conversation ADD COLUMN last_resource_number INTEGER NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE conversation DROP COLUMN last_resource_number;
DROP INDEX IF EXISTS idx_conversation_resource_uri;
DROP INDEX IF EXISTS idx_conversation_resource_handle;
DROP TABLE IF EXISTS conversation_resource;

CREATE TABLE IF NOT EXISTS conversation_artifact (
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

CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_artifact_handle_id ON conversation_artifact (handle_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_artifact_conversation_id_url ON conversation_artifact (conversation_id, url);
