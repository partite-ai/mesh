-- +goose Up
CREATE INDEX IF NOT EXISTS idx_trace_request_trace_id_id ON trace_request (trace_id, id);
CREATE INDEX IF NOT EXISTS idx_trace_message_hop_created_at ON trace_message (hop_id, created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_message_hop_created_at;
DROP INDEX IF EXISTS idx_trace_request_trace_id_id;
