-- +goose Up

-- A trace records when a request was last added to it, so retention finds
-- idle traces through an index instead of checking each one's requests.
ALTER TABLE trace ADD COLUMN last_activity_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00+00:00';

UPDATE trace SET last_activity_at = max(
    created_at,
    coalesce((SELECT max(created_at) FROM trace_request WHERE trace_request.trace_id = trace.id), created_at)
);

-- +goose StatementBegin
CREATE TRIGGER trace_request_marks_activity AFTER INSERT ON trace_request
BEGIN
    UPDATE trace SET last_activity_at = NEW.created_at WHERE id = NEW.trace_id;
END;
-- +goose StatementEnd

CREATE INDEX IF NOT EXISTS idx_trace_last_activity_at ON trace (last_activity_at);

-- +goose Down
DROP INDEX IF EXISTS idx_trace_last_activity_at;
DROP TRIGGER IF EXISTS trace_request_marks_activity;
ALTER TABLE trace DROP COLUMN last_activity_at;
