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
-- name: FindAssetInfosByConversationID
-- The assets the resources of a conversation are held in.
SELECT conversation_asset.id, expose_to_model, size, filename, content_type
FROM conversation_asset
WHERE conversation_asset.id IN (
    SELECT asset_id FROM conversation_resource
    WHERE conversation_resource.conversation_id = :conversation_id
);

-- name: DeleteUnusedAssets
-- Deletes up to :limit assets stored before :stored_before that no resource
-- is held in.
DELETE FROM conversation_asset
WHERE id IN (
    SELECT id FROM conversation_asset
    WHERE created_at < :stored_before
    AND NOT EXISTS (
        SELECT 1 FROM conversation_resource
        WHERE conversation_resource.asset_id = conversation_asset.id
    )
    LIMIT :limit
);
