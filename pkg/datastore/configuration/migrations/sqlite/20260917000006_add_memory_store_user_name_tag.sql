-- +goose Up

-- The tag key that holds the name of the person a request came from. Ingest
-- writes that name as the speaker of the document, so the memory engine
-- resolves the same person to one entity across conversations.
ALTER TABLE memory_store ADD COLUMN user_name_tag_key TEXT;

-- +goose Down

ALTER TABLE memory_store DROP COLUMN user_name_tag_key;
