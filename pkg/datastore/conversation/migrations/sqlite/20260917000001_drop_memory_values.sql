-- +goose Up

DROP INDEX IF EXISTS idx_memory_value_conversation;

DROP INDEX IF EXISTS idx_memory_value;

DROP TABLE IF EXISTS memory_value;

-- +goose Down

-- Memory values are gone for good. A down migration that recreated the table
-- would recreate it empty, so it recreates nothing.
