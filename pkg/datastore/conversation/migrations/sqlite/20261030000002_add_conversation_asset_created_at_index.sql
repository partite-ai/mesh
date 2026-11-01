-- +goose Up
-- The sweep of unused assets finds them by when they were stored.
CREATE INDEX IF NOT EXISTS idx_conversation_asset_created_at ON conversation_asset (created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_asset_created_at;
