-- +goose Up

-- The replies waiting to resume their runs, which the delivery loop takes in
-- ID order and reads the earliest retry of. Only those rows are in the index,
-- so it stays small however many finished requests the queue keeps.
CREATE INDEX IF NOT EXISTS idx_mcp_queue_request_reply_waiting
    ON mcp_queue_request (id)
    WHERE status = 3
    AND response_correlation_key IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_queue_request_reply_waiting;
