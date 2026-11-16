-- +goose Up

-- The content of an asset is kept in a blob: in the blob's data when it is
-- small, else in the blob store under blob_key. Each blob belongs to the one
-- asset that names it.
CREATE TABLE conversation_blob (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    size       INTEGER NOT NULL,
    data       BLOB,
    blob_key   TEXT,
    created_at TIMESTAMP NOT NULL
);

-- Deleting a blob whose content is in the blob store queues its key here, in
-- the same transaction, and a cleanup deletes the content from the blob store.
CREATE TABLE conversation_blob_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    blob_key        TEXT NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);
CREATE INDEX idx_conversation_blob_pending_delete_last_attempt_at ON conversation_blob_pending_delete (last_attempt_at);

-- +goose StatementBegin
CREATE TRIGGER conversation_blob_queues_its_content AFTER DELETE ON conversation_blob
WHEN OLD.blob_key IS NOT NULL
BEGIN
    INSERT INTO conversation_blob_pending_delete (blob_key, enqueued_at) VALUES (OLD.blob_key, NOW());
END;
-- +goose StatementEnd

-- The trigger that releases an asset names the columns that move, so it is
-- dropped first, and made again below.
DROP TRIGGER IF EXISTS conversation_resource_releases_asset;

-- Each asset's content moves to a blob with the asset's id. A column added
-- here can't be NOT NULL, and one with a foreign key couldn't be dropped
-- again, so blob_id has neither; every asset is written with one.
INSERT INTO conversation_blob (id, size, data, blob_key, created_at)
SELECT id, size, data, blob_key, created_at FROM conversation_asset;
ALTER TABLE conversation_asset ADD COLUMN blob_id INTEGER;
UPDATE conversation_asset SET blob_id = id;
ALTER TABLE conversation_asset DROP COLUMN data;
ALTER TABLE conversation_asset DROP COLUMN blob_key;
ALTER TABLE conversation_asset DROP COLUMN size;

-- A deleted asset takes its blob with it.
-- +goose StatementBegin
CREATE TRIGGER conversation_asset_deletes_its_blob AFTER DELETE ON conversation_asset
BEGIN
    DELETE FROM conversation_blob WHERE id = OLD.blob_id;
END;
-- +goose StatementEnd

-- When the last resource naming an asset is deleted, the asset is deleted
-- with it.
-- +goose StatementBegin
CREATE TRIGGER conversation_resource_releases_asset AFTER DELETE ON conversation_resource
WHEN OLD.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset WHERE id = OLD.asset_id
    AND NOT EXISTS (SELECT 1 FROM conversation_resource WHERE asset_id = OLD.asset_id);
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS conversation_resource_releases_asset;
DROP TRIGGER IF EXISTS conversation_asset_deletes_its_blob;

ALTER TABLE conversation_asset ADD COLUMN size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversation_asset ADD COLUMN data BLOB;
ALTER TABLE conversation_asset ADD COLUMN blob_key TEXT;
UPDATE conversation_asset SET
    size = (SELECT size FROM conversation_blob WHERE id = conversation_asset.blob_id),
    data = (SELECT data FROM conversation_blob WHERE id = conversation_asset.blob_id),
    blob_key = (SELECT blob_key FROM conversation_blob WHERE id = conversation_asset.blob_id);
ALTER TABLE conversation_asset DROP COLUMN blob_id;

DROP TRIGGER IF EXISTS conversation_blob_queues_its_content;
DROP TABLE conversation_blob_pending_delete;
DROP TABLE conversation_blob;

-- +goose StatementBegin
CREATE TRIGGER conversation_resource_releases_asset AFTER DELETE ON conversation_resource
WHEN OLD.asset_id IS NOT NULL
BEGIN
    DELETE FROM conversation_asset WHERE id = OLD.asset_id AND blob_key IS NULL
    AND NOT EXISTS (SELECT 1 FROM conversation_resource WHERE asset_id = OLD.asset_id);
    INSERT INTO conversation_asset_unlinked (asset_id, reclaim_at)
    SELECT id, NOW() FROM conversation_asset WHERE id = OLD.asset_id AND blob_key IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM conversation_resource WHERE asset_id = OLD.asset_id)
    ON CONFLICT (asset_id) DO UPDATE SET reclaim_at = excluded.reclaim_at;
END;
-- +goose StatementEnd
