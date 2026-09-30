-- +goose Up

-- The tags of the conversation that produced a request, copied onto it when it is
-- queued.
--
-- A subscription's criteria are matched against this column in the statement that
-- claims the request, so delivery is one indexed query with no limit on how far
-- back it looks.
ALTER TABLE mcp_queue_request ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE mcp_queue_request DROP COLUMN tags;
