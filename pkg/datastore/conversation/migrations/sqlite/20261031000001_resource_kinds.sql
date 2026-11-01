-- +goose Up
-- A resource is one of several kinds: a file a client attached, an image or
-- audio block a tool returned, a server resource that came with its content, a
-- server resource known only by URI, or what a read returned. A kind whose
-- content mesh has names the asset that holds it, and that is what keeps the
-- asset: a sweep deletes assets no resource names. 20261031000002 fills in the
-- asset of the resources already stored.
ALTER TABLE conversation_resource ADD COLUMN kind TEXT NOT NULL DEFAULT 'link';
ALTER TABLE conversation_resource ADD COLUMN asset_id INTEGER;
ALTER TABLE conversation_resource ADD COLUMN size INTEGER;
ALTER TABLE conversation_resource ADD COLUMN last_modified TIMESTAMP;
ALTER TABLE conversation_resource ADD COLUMN user_only INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversation_resource ADD COLUMN read_of_handle TEXT;
ALTER TABLE conversation_resource ADD COLUMN read_offset INTEGER;
ALTER TABLE conversation_resource ADD COLUMN read_limit INTEGER;

UPDATE conversation_resource SET kind = 'file' WHERE source = 'asset';

-- Only a link is taken in once: every other kind holds content that may differ
-- each time it arrives.
DROP INDEX IF EXISTS idx_conversation_resource_uri;
CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_resource_link_uri ON conversation_resource (conversation_id, source, uri) WHERE kind = 'link';
CREATE INDEX IF NOT EXISTS idx_conversation_resource_asset_id ON conversation_resource (asset_id);

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_resource_asset_id;
DROP INDEX IF EXISTS idx_conversation_resource_link_uri;
-- The code before the resource kinds reads links, and files held in assets by
-- their asset:// URI. Files the new code wrote have neither source nor URI.
DELETE FROM conversation_resource WHERE kind <> 'link' AND source <> 'asset';
CREATE UNIQUE INDEX IF NOT EXISTS idx_conversation_resource_uri ON conversation_resource (conversation_id, source, uri);

ALTER TABLE conversation_resource DROP COLUMN read_limit;
ALTER TABLE conversation_resource DROP COLUMN read_offset;
ALTER TABLE conversation_resource DROP COLUMN read_of_handle;
ALTER TABLE conversation_resource DROP COLUMN user_only;
ALTER TABLE conversation_resource DROP COLUMN last_modified;
ALTER TABLE conversation_resource DROP COLUMN size;
ALTER TABLE conversation_resource DROP COLUMN asset_id;
ALTER TABLE conversation_resource DROP COLUMN kind;
