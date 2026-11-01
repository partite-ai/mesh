-- +goose Up
-- Deleting a trace cascades through these columns. Without the indexes each
-- delete scans the tables.
CREATE INDEX IF NOT EXISTS idx_trace_hop_parent_id ON trace_hop (parent_id);
CREATE INDEX IF NOT EXISTS idx_trace_message_hop_id ON trace_message (hop_id);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_message_hop_id;
DROP INDEX IF EXISTS idx_trace_hop_parent_id;
