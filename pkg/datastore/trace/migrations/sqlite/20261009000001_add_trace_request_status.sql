-- +goose Up
-- How the request a trace records ended, and its final output when it was
-- cancelled. The mesh reports both, so a trace stored apart from its
-- conversation can still show them. NULL status means the trace was recorded
-- before status was kept.
ALTER TABLE trace_request ADD COLUMN status TEXT;
ALTER TABLE trace_request ADD COLUMN status_data TEXT;

-- +goose Down
ALTER TABLE trace_request DROP COLUMN status_data;
ALTER TABLE trace_request DROP COLUMN status;
