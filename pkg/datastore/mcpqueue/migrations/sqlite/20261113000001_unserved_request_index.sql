-- +goose Up

-- The sweep also looks at requests a relay claimed whose lease expired, so the
-- index it pages through holds claimed requests as well as unclaimed ones. Only
-- those rows are in it, so it stays small however many finished requests the
-- queue keeps.
CREATE INDEX IF NOT EXISTS idx_mcp_queue_request_unserved
    ON mcp_queue_request (id)
    WHERE status IN (0, 1)
    AND (required_tool_hash IS NOT NULL OR required_capability IS NOT NULL);

DROP INDEX IF EXISTS idx_mcp_queue_request_waiting;

-- +goose Down
CREATE INDEX IF NOT EXISTS idx_mcp_queue_request_waiting
    ON mcp_queue_request (id)
    WHERE status = 0
    AND (required_tool_hash IS NOT NULL OR required_capability IS NOT NULL);

DROP INDEX IF EXISTS idx_mcp_queue_request_unserved;
