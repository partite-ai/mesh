-- +goose Up
-- Traces are filtered by the snapshot they ran on, often within a window of
-- time. created_at is in the index so a busy mesh in a narrow window is a range
-- read rather than every trace of the mesh.
CREATE INDEX IF NOT EXISTS idx_trace_snapshot_id_created_at ON trace (snapshot_id, created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_snapshot_id_created_at;
