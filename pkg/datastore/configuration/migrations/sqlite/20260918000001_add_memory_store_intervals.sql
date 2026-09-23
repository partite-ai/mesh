-- +goose Up

-- How often the memory engine plans each layer of this store: how often the
-- turns it has taken are packed into extraction work, and how often the facts
-- they produced are queued into consolidation passes.
--
-- The two are apart because they cost differently. Extraction runs on the order
-- of minutes, so a turn becomes facts while the conversation it came from is
-- still going. Consolidation runs on the order of hours: a pass reads every
-- fact that is pending in a group and rewrites the observations over them, so
-- one pass over a day of content costs far less than twelve passes over two
-- hours of it.
ALTER TABLE memory_store ADD COLUMN extract_interval_seconds INTEGER NOT NULL DEFAULT 300;
ALTER TABLE memory_store ADD COLUMN consolidate_interval_seconds INTEGER NOT NULL DEFAULT 28800;

-- +goose Down

ALTER TABLE memory_store DROP COLUMN consolidate_interval_seconds;
ALTER TABLE memory_store DROP COLUMN extract_interval_seconds;
