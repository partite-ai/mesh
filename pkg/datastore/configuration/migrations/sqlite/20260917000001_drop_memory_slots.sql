-- +goose Up

DROP TRIGGER IF EXISTS insert_agent_version_copy_memory_slots;

DROP INDEX IF EXISTS idx_memory_slot_agent_version_name;

DROP TABLE IF EXISTS memory_slot;

-- +goose Down

-- Memory slots are gone for good. A down migration that recreated the table
-- would recreate it empty, so it recreates nothing.
