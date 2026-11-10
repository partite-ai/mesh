-- name: CreateAsset
INSERT INTO 
    conversation_asset(
      expose_to_model,
      size,
      filename,
      content_type,
      data,
      created_at
    )
VALUES 
    (:expose_to_model, :size, :filename, :content_type, :data, NOW()) RETURNING *;

-- name: GetAssetInfo
SELECT id, expose_to_model, size, filename, content_type FROM conversation_asset WHERE id = :id;

-- name: GetAssetData
SELECT data FROM conversation_asset WHERE id = :id;

-- name: DeleteAsset
DELETE FROM conversation_asset WHERE id = :id;
-- name: DeleteUnlinkedAssets
-- Deletes up to :limit assets stored before :stored_before that no resource
-- has named.
DELETE FROM conversation_asset
WHERE id IN (
    SELECT conversation_asset_unlinked.asset_id FROM conversation_asset_unlinked
    JOIN conversation_asset ON conversation_asset.id = conversation_asset_unlinked.asset_id
    WHERE conversation_asset.created_at < :stored_before
    LIMIT :limit
);
