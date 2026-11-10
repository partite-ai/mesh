-- +goose Up

-- A conversation records when something was last added to it, so retention
-- finds idle conversations through an index instead of checking each one's
-- requests and outputs. Adding a request or an output moves it forward.
ALTER TABLE conversation ADD COLUMN last_activity_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00+00:00';

UPDATE conversation SET last_activity_at = max(
    created_at,
    coalesce((SELECT max(created_at) FROM conversation_request WHERE conversation_request.conversation_id = conversation.id), created_at),
    coalesce((
        SELECT max(conversation_request_output.created_at) FROM conversation_request
        JOIN conversation_request_output ON conversation_request_output.request_id = conversation_request.id
        WHERE conversation_request.conversation_id = conversation.id
    ), created_at)
);

-- +goose StatementBegin
CREATE TRIGGER conversation_request_marks_activity AFTER INSERT ON conversation_request
BEGIN
    UPDATE conversation SET last_activity_at = NEW.created_at WHERE id = NEW.conversation_id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER conversation_request_output_marks_activity AFTER INSERT ON conversation_request_output
BEGIN
    UPDATE conversation SET last_activity_at = NEW.created_at
    WHERE id = (SELECT conversation_id FROM conversation_request WHERE id = NEW.request_id);
END;
-- +goose StatementEnd

CREATE INDEX IF NOT EXISTS idx_conversation_last_activity_at ON conversation (last_activity_at);
-- Only finding idle conversations used it.
DROP INDEX IF EXISTS idx_conversation_created_at;

-- +goose Down
CREATE INDEX IF NOT EXISTS idx_conversation_created_at ON conversation (created_at);
DROP INDEX IF EXISTS idx_conversation_last_activity_at;
DROP TRIGGER IF EXISTS conversation_request_output_marks_activity;
DROP TRIGGER IF EXISTS conversation_request_marks_activity;
ALTER TABLE conversation DROP COLUMN last_activity_at;
