-- +goose Up

-- Whether the runtime traces this conversation. The client sets it when it
-- starts the conversation.
ALTER TABLE conversation ADD COLUMN tracing_enabled BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down

ALTER TABLE conversation DROP COLUMN tracing_enabled;
