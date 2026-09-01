-- +goose Up
ALTER TABLE conversation ADD COLUMN external_id TEXT;
ALTER TABLE conversation ADD COLUMN tags TEXT;
ALTER TABLE conversation_request ADD COLUMN tags TEXT;
CREATE UNIQUE INDEX idx_conversation_external_id
    ON conversation (external_id)
    WHERE external_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_external_id;
ALTER TABLE conversation_request DROP COLUMN tags;
ALTER TABLE conversation DROP COLUMN tags;
ALTER TABLE conversation DROP COLUMN external_id;
