-- +goose Up
-- Every hop, every request's end and every evaluation finds a request's trace
-- by the conversation request. Without the index each lookup scans the table.
-- It is not unique: the cloud keeps the traces of several meshes, and two of
-- them can send the same conversation request ID.
CREATE INDEX IF NOT EXISTS idx_trace_request_conversation_request_id ON trace_request (conversation_request_id);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_request_conversation_request_id;
