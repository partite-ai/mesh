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
-- name: LinkAssetToConversation
INSERT INTO conversation_asset_link (conversation_id, asset_id)
VALUES (:conversation_id, :asset_id)
ON CONFLICT DO NOTHING;

-- name: GetLinkedAssetInfo
SELECT conversation_asset.id, expose_to_model, size, filename, content_type
FROM conversation_asset
JOIN conversation_asset_link ON conversation_asset_link.asset_id = conversation_asset.id
WHERE conversation_asset_link.conversation_id = :conversation_id AND conversation_asset.id = :id;

-- name: DeleteUnlinkedAssets
-- Deletes up to :limit assets stored before :stored_before that no
-- conversation links.
DELETE FROM conversation_asset
WHERE id IN (
    SELECT id FROM conversation_asset
    WHERE created_at < :stored_before
    AND NOT EXISTS (
        SELECT 1 FROM conversation_asset_link
        WHERE conversation_asset_link.asset_id = conversation_asset.id
    )
    LIMIT :limit
);
