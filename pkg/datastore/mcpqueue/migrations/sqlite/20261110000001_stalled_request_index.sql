-- +goose Up

-- The sweep pages through the tool calls and resource reads nothing has
-- claimed, in ID order. Only those rows are in the index, so it stays small
-- however many finished requests the queue keeps.
CREATE INDEX IF NOT EXISTS idx_mcp_queue_request_waiting
    ON mcp_queue_request (id)
    WHERE status = 0
    AND (required_tool_hash IS NOT NULL OR required_capability IS NOT NULL);

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_queue_request_waiting;
