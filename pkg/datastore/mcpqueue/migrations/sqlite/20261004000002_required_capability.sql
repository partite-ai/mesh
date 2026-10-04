-- +goose Up

-- The server capability a relay must have declared to serve a request, such as
-- resources for a resources/read. Null for a tool call, which is routed by its
-- definition hash instead.
ALTER TABLE mcp_queue_request ADD COLUMN required_capability TEXT;

-- +goose Down
ALTER TABLE mcp_queue_request DROP COLUMN required_capability;
