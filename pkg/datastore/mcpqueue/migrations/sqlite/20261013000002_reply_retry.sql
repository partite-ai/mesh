-- +goose Up

-- A relay reply that failed to resume its run is tried again at reply_retry_at,
-- after reply_attempts tries, so it does not hold up the replies behind it.
ALTER TABLE mcp_queue_request ADD COLUMN reply_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mcp_queue_request ADD COLUMN reply_retry_at TIMESTAMP;

-- +goose Down
ALTER TABLE mcp_queue_request DROP COLUMN reply_retry_at;
ALTER TABLE mcp_queue_request DROP COLUMN reply_attempts;
