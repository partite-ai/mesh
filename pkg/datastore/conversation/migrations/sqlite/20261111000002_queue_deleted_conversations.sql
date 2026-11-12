-- +goose Up
-- A deleted conversation is queued by its internal id, by a trigger, so every
-- way of deleting one queues the removal of its workspace data. Conversations
-- queued before are dropped.
-- +goose StatementBegin
DROP TABLE IF EXISTS conversation_pending_delete;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE conversation_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER conversation_queue_workspace_data
AFTER DELETE ON conversation
BEGIN
    INSERT INTO conversation_pending_delete (conversation_id, enqueued_at)
    VALUES (OLD.id, datetime('now', 'subsec'));
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS conversation_queue_workspace_data;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS conversation_pending_delete;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE conversation_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);
-- +goose StatementEnd
