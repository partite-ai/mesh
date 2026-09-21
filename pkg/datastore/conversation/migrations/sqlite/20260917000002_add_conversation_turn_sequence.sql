-- +goose Up

-- The sequence of the turn a conversation recorded last. A recorder allocates
-- the next one from it, so the turns of a conversation are numbered from one
-- with no gap between them.
ALTER TABLE conversation ADD COLUMN last_turn_sequence INTEGER NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE conversation DROP COLUMN last_turn_sequence;
