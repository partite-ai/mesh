-- +goose Up
-- +goose StatementBegin
DROP TABLE IF EXISTS webhook_handler;

CREATE TABLE IF NOT EXISTS webhook_handler_artifact (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    artifact_bytes   BLOB NOT NULL,
    artifact_sha256  TEXT NOT NULL,
    created_at       TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS webhook_handler (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_destination_id INTEGER NOT NULL,
    type                   TEXT NOT NULL,
    artifact_id            INTEGER NOT NULL,
    config                 TEXT,
    created_at             TIMESTAMP NOT NULL,
    updated_at             TIMESTAMP NOT NULL,

    FOREIGN KEY (webhook_destination_id) REFERENCES webhook_destination (id) ON DELETE CASCADE,
    FOREIGN KEY (artifact_id) REFERENCES webhook_handler_artifact (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_handler_webhook_destination_id ON webhook_handler (webhook_destination_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS webhook_handler;
DROP TABLE IF EXISTS webhook_handler_artifact;

CREATE TABLE IF NOT EXISTS webhook_handler (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_destination_id INTEGER NOT NULL,
    type                   TEXT NOT NULL,
    code                   BLOB NOT NULL,
    config                 TEXT,
    created_at             TIMESTAMP NOT NULL,
    updated_at             TIMESTAMP NOT NULL,

    FOREIGN KEY (webhook_destination_id) REFERENCES webhook_destination (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_handler_webhook_destination_id ON webhook_handler (webhook_destination_id);
-- +goose StatementEnd
