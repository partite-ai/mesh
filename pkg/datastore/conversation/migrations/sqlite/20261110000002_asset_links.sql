-- +goose Up

-- An asset is kept while a resource names it. When the last resource naming it
-- is deleted, with its conversation, the asset is deleted too. An asset no
-- resource has named yet is listed in conversation_asset_unlinked, and the
-- retention worker deletes it a day after it was stored.
CREATE TABLE IF NOT EXISTS conversation_asset_unlinked (
    asset_id INTEGER PRIMARY KEY REFERENCES conversation_asset (id) ON DELETE CASCADE
);

INSERT INTO conversation_asset_unlinked (asset_id)
SELECT id FROM conversation_asset
WHERE NOT EXISTS (
    SELECT 1 FROM conversation_resource WHERE conversation_resource.asset_id = conversation_asset.id
);

-- +goose StatementBegin
CREATE TRIGGER conversation_asset_starts_unlinked AFTER INSERT ON conversation_asset
BEGIN
    INSERT INTO conversation_asset_unlinked (asset_id) VALUES (NEW.id);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER conversation_resource_links_asset AFTER INSERT ON conversation_resource
WHEN NEW.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset_unlinked WHERE asset_id = NEW.asset_id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER conversation_resource_releases_asset AFTER DELETE ON conversation_resource
WHEN OLD.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset WHERE id = OLD.asset_id
    AND NOT EXISTS (SELECT 1 FROM conversation_resource WHERE asset_id = OLD.asset_id);
END;
-- +goose StatementEnd

-- The sweep that walked assets by when they were stored is gone.
DROP INDEX IF EXISTS idx_conversation_asset_created_at;

-- +goose Down
CREATE INDEX IF NOT EXISTS idx_conversation_asset_created_at ON conversation_asset (created_at);
DROP TRIGGER IF EXISTS conversation_resource_releases_asset;
DROP TRIGGER IF EXISTS conversation_resource_links_asset;
DROP TRIGGER IF EXISTS conversation_asset_starts_unlinked;
DROP TABLE IF EXISTS conversation_asset_unlinked;
