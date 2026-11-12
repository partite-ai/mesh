-- +goose Up
-- Traces are filtered by the status of their requests. Without the index each
-- filter scans the table.
CREATE INDEX IF NOT EXISTS idx_trace_request_status_trace_id ON trace_request (status, trace_id);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_request_status_trace_id;
