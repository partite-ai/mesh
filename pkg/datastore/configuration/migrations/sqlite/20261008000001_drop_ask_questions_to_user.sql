-- +goose Up

-- An agent asks the user questions by holding the ask_question task, like any
-- other task, so the flag that granted it on the agent version is gone.
ALTER TABLE agent_version DROP COLUMN ask_questions_to_user;

-- +goose Down

ALTER TABLE agent_version ADD COLUMN ask_questions_to_user INTEGER;
