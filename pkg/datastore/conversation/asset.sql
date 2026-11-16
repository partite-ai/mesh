-- name: createAsset
INSERT INTO 
    conversation_asset(
      expose_to_model,
      size,
      filename,
      content_type,
      data,
      blob_key,
      created_at
    )
VALUES 
    (:expose_to_model, :size, :filename, :content_type, :data, :blob_key, NOW()) RETURNING *;

-- name: GetAssetInfo
SELECT id, expose_to_model, size, filename, content_type, blob_key FROM conversation_asset WHERE id = :id;

-- name: GetAssetData
SELECT data FROM conversation_asset WHERE id = :id;

-- name: deleteInlineAsset
DELETE FROM conversation_asset WHERE id = :id AND blob_key IS NULL;

-- name: insertUnlinkedBlobAsset
INSERT INTO conversation_asset_unlinked (asset_id, reclaim_at)
SELECT id, :reclaim_at FROM conversation_asset WHERE id = :id AND blob_key IS NOT NULL
ON CONFLICT (asset_id) DO UPDATE SET reclaim_at = excluded.reclaim_at;

-- name: insertUnlinkedAsset
INSERT INTO conversation_asset_unlinked (asset_id, reclaim_at) VALUES (:asset_id, :reclaim_at);

-- name: FindAssetsDueToBeReclaimed
-- Up to :limit assets no resource names that are due to be reclaimed by :now,
-- the longest due first.
SELECT conversation_asset.id, conversation_asset.blob_key
FROM conversation_asset_unlinked
JOIN conversation_asset ON conversation_asset.id = conversation_asset_unlinked.asset_id
WHERE conversation_asset_unlinked.reclaim_at <= :now
ORDER BY conversation_asset_unlinked.reclaim_at
LIMIT :limit;

-- name: deleteUnlinkedAssets
-- Deletes the assets with these ids that no resource names.
DELETE FROM conversation_asset
WHERE id IN (:ids!) AND id IN (SELECT asset_id FROM conversation_asset_unlinked);
