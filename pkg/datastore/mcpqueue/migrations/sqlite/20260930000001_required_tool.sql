-- +goose Up

-- The tool a queued call names, and the hash of the definition it was built from.
--
-- The hash is capability routing: only a relay that declared that exact
-- definition may claim the call, so a relay running an older schema never takes
-- arguments shaped for a newer one. The name is carried for logs and for the
-- sweep that fails calls no attached relay can serve.
--
-- Both are null for anything that is not a tool call, and the claim lets any
-- relay take those.
ALTER TABLE mcp_queue_request ADD COLUMN required_tool TEXT;
ALTER TABLE mcp_queue_request ADD COLUMN required_tool_hash TEXT;

CREATE INDEX IF NOT EXISTS idx_mcp_queue_request_required_tool_hash
    ON mcp_queue_request (connection_id, status, required_tool_hash);

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_queue_request_required_tool_hash;
ALTER TABLE mcp_queue_request DROP COLUMN required_tool_hash;
ALTER TABLE mcp_queue_request DROP COLUMN required_tool;
