-- +goose Up

-- A route is how traffic is split across a mesh's versions, and a segment of zero
-- already expresses "this version takes none". An enabled flag was a second way to
-- say the same thing, one that silently sent everything to the draft instead of
-- wherever the segments pointed.
ALTER TABLE route DROP COLUMN enabled;

-- +goose Down
ALTER TABLE route ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT TRUE;
