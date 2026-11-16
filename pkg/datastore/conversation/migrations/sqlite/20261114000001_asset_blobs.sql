-- +goose Up

-- An asset's bytes are in the blob store, under blob_key, or in data for an
-- asset stored before there was a blob store.
--
-- The triggers that name conversation_asset go first: renaming a table checks
-- the triggers that name the table it replaces. The table of unlinked assets
-- is made again, with when each is to be reclaimed; it is filled once
-- conversation_asset is rebuilt.
DROP TRIGGER IF EXISTS conversation_resource_links_asset;
DROP TRIGGER IF EXISTS conversation_resource_releases_asset;
DROP TRIGGER IF EXISTS conversation_asset_starts_unlinked;
DROP TABLE conversation_asset_unlinked;

-- An asset no resource names is listed here, and the retention worker deletes
-- it, and its blob, once reclaim_at has passed. A new asset is listed when it
-- is stored, to be reclaimed a day later.
CREATE TABLE conversation_asset_unlinked (
    asset_id   INTEGER PRIMARY KEY REFERENCES conversation_asset (id) ON DELETE CASCADE,
    reclaim_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_conversation_asset_unlinked_reclaim_at ON conversation_asset_unlinked (reclaim_at);

CREATE TABLE conversation_asset_new (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    size            INTEGER NOT NULL,
    filename        TEXT NOT NULL,
    expose_to_model INTEGER NOT NULL,
    content_type    TEXT,
    data            BLOB,
    blob_key        TEXT,
    created_at      TIMESTAMP NOT NULL
);

INSERT INTO conversation_asset_new (id, size, filename, expose_to_model, content_type, data, created_at)
SELECT id, size, filename, expose_to_model, content_type, data, created_at FROM conversation_asset;

-- The new table counts ids on from where the old one stopped, so the id of an
-- asset deleted before this is never given out again.
DELETE FROM sqlite_sequence WHERE name = 'conversation_asset_new';
INSERT INTO sqlite_sequence (name, seq)
SELECT 'conversation_asset_new', seq FROM sqlite_sequence WHERE name = 'conversation_asset';

DROP TABLE conversation_asset;
ALTER TABLE conversation_asset_new RENAME TO conversation_asset;

-- The day is added to the date, keeping the time and its offset as written.
INSERT INTO conversation_asset_unlinked (asset_id, reclaim_at)
SELECT id, date(substr(created_at, 1, 10), '+1 day') || substr(created_at, 11) FROM conversation_asset
WHERE NOT EXISTS (
    SELECT 1 FROM conversation_resource WHERE conversation_resource.asset_id = conversation_asset.id
);

-- When the last resource naming an asset is deleted, an asset with its bytes
-- in data is deleted with it. One with its bytes in the blob store is listed
-- to be reclaimed now, since the blob can't be deleted in this transaction.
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

-- A resource naming an asset takes it off the unlinked list. An asset already
-- due to be reclaimed may have lost its blob, so no resource may name it.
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

-- +goose Down

-- Assets in the blob store have no bytes here, so they are dropped.
DROP TRIGGER IF EXISTS conversation_resource_links_asset;
DROP TRIGGER IF EXISTS conversation_resource_releases_asset;
DROP TABLE conversation_asset_unlinked;
CREATE TABLE conversation_asset_unlinked (
    asset_id INTEGER PRIMARY KEY REFERENCES conversation_asset (id) ON DELETE CASCADE
);

CREATE TABLE conversation_asset_old (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    size            INTEGER NOT NULL,
    filename        TEXT NOT NULL,
    expose_to_model INTEGER NOT NULL,
    data            BLOB NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    content_type    TEXT
);

INSERT INTO conversation_asset_old (id, size, filename, expose_to_model, data, created_at, content_type)
SELECT id, size, filename, expose_to_model, data, created_at, content_type FROM conversation_asset
WHERE blob_key IS NULL;

DELETE FROM sqlite_sequence WHERE name = 'conversation_asset_old';
INSERT INTO sqlite_sequence (name, seq)
SELECT 'conversation_asset_old', seq FROM sqlite_sequence WHERE name = 'conversation_asset';

DROP TABLE conversation_asset;
ALTER TABLE conversation_asset_old RENAME TO conversation_asset;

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
    DELETE FROM conversation_asset_unlinked WHERE asset_id = NEW.asset_id;
END;
-- +goose StatementEnd
