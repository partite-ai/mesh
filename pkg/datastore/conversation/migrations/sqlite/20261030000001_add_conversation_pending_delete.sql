-- +goose Up
-- The workspace data of a conversation is keyed by the conversation's id, not
-- tied to it by a foreign key, so deleting the conversation leaves it behind.
-- A deleted conversation is queued here until a worker removes that data.
CREATE TABLE IF NOT EXISTS conversation_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);

-- Deleting a conversation cascades through these columns, and finding idle
-- conversations reads them. Without the indexes each delete scans the tables.
CREATE INDEX IF NOT EXISTS idx_conversation_created_at ON conversation (created_at);
CREATE INDEX IF NOT EXISTS idx_conversation_request_conversation_id_created_at ON conversation_request (conversation_id, created_at);
CREATE INDEX IF NOT EXISTS idx_conversation_request_output_in_reply_to_id ON conversation_request_output (in_reply_to);
CREATE INDEX IF NOT EXISTS idx_checkpoint_conversation_id ON checkpoint (conversation_id);
CREATE INDEX IF NOT EXISTS idx_work_item_conversation_id ON work_item (conversation_id);
CREATE INDEX IF NOT EXISTS idx_work_item_request_id ON work_item (request_id);
CREATE INDEX IF NOT EXISTS idx_notification_channel_queue_request_output_id ON notification_channel_queue (request_output_id);

-- +goose Down
DROP INDEX IF EXISTS idx_notification_channel_queue_request_output_id;
DROP INDEX IF EXISTS idx_work_item_request_id;
DROP INDEX IF EXISTS idx_work_item_conversation_id;
DROP INDEX IF EXISTS idx_checkpoint_conversation_id;
DROP INDEX IF EXISTS idx_conversation_request_output_in_reply_to_id;
DROP INDEX IF EXISTS idx_conversation_request_conversation_id_created_at;
DROP INDEX IF EXISTS idx_conversation_created_at;
DROP TABLE IF EXISTS conversation_pending_delete;
