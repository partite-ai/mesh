-- +goose Up
-- An asset is stored on its own and then linked into the conversations that
-- show it. Deleting a conversation drops its links, and a sweep deletes assets
-- left with none. 20261030000003 links the assets already stored.
CREATE TABLE IF NOT EXISTS conversation_asset_link (
    conversation_id INTEGER NOT NULL REFERENCES conversation (id) ON DELETE CASCADE,
    asset_id        INTEGER NOT NULL REFERENCES conversation_asset (id) ON DELETE CASCADE,
    PRIMARY KEY (conversation_id, asset_id)
);

CREATE INDEX IF NOT EXISTS idx_conversation_asset_link_asset_id ON conversation_asset_link (asset_id);
CREATE INDEX IF NOT EXISTS idx_conversation_asset_created_at ON conversation_asset (created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_asset_created_at;
DROP INDEX IF EXISTS idx_conversation_asset_link_asset_id;
DROP TABLE IF EXISTS conversation_asset_link;
