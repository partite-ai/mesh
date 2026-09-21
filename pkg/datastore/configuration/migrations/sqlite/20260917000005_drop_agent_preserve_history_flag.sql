-- +goose Up

-- The conversation history of an agent is now stated by the memory interaction
-- profile it holds, so the flag on the agent version is gone.
ALTER TABLE agent_version DROP COLUMN preserve_conversation_history;

-- +goose Down

ALTER TABLE agent_version ADD COLUMN preserve_conversation_history INTEGER;
