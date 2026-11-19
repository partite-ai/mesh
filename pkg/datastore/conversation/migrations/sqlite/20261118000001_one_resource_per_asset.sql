-- +goose Up

-- An asset belongs to the one resource that names it, and is stored in the
-- transaction that adds that resource, so no asset waits to be named and none
-- is listed as unlinked. An asset no resource names is deleted here, with its
-- blob. Where several resources name one asset, all but the first are deleted.
DROP TRIGGER IF EXISTS conversation_resource_links_asset;
DROP TRIGGER IF EXISTS conversation_resource_releases_asset;
DROP TABLE conversation_asset_unlinked;

DELETE FROM conversation_resource
WHERE EXISTS (
    SELECT 1 FROM conversation_resource earlier
    WHERE earlier.asset_id = conversation_resource.asset_id AND earlier.id < conversation_resource.id
);

DELETE FROM conversation_asset
WHERE NOT EXISTS (SELECT 1 FROM conversation_resource WHERE conversation_resource.asset_id = conversation_asset.id);

DROP INDEX IF EXISTS idx_conversation_resource_asset_id;
CREATE UNIQUE INDEX idx_conversation_resource_asset_id ON conversation_resource (asset_id);

-- A deleted resource takes its asset with it.
-- +goose StatementBegin
CREATE TRIGGER conversation_resource_deletes_its_asset AFTER DELETE ON conversation_resource
WHEN OLD.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset WHERE id = OLD.asset_id;
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS conversation_resource_deletes_its_asset;
DROP INDEX IF EXISTS idx_conversation_resource_asset_id;
CREATE INDEX idx_conversation_resource_asset_id ON conversation_resource (asset_id);

CREATE TABLE conversation_asset_unlinked (
    asset_id   INTEGER PRIMARY KEY REFERENCES conversation_asset (id) ON DELETE CASCADE,
    reclaim_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_conversation_asset_unlinked_reclaim_at ON conversation_asset_unlinked (reclaim_at);

-- +goose StatementBegin
CREATE TRIGGER conversation_resource_releases_asset AFTER DELETE ON conversation_resource
WHEN OLD.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset WHERE id = OLD.asset_id
    AND NOT EXISTS (SELECT 1 FROM conversation_resource WHERE asset_id = OLD.asset_id);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER conversation_resource_links_asset AFTER INSERT ON conversation_resource
WHEN NEW.asset_id IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'the asset is due to be reclaimed')
    WHERE EXISTS (
        SELECT 1 FROM conversation_asset_unlinked WHERE asset_id = NEW.asset_id AND reclaim_at <= NOW()
    );
    DELETE FROM conversation_asset_unlinked WHERE asset_id = NEW.asset_id;
END;
-- +goose StatementEnd
