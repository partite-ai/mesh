-- name: CreateAsset
INSERT INTO 
    conversation_asset(
      expose_to_model,
      filename,
      content_type,
      blob_id,
      created_at
    )
VALUES 
    (:expose_to_model, :filename, :content_type, :blob_id, NOW()) RETURNING *;

-- name: GetAssetInfo
SELECT
    conversation_asset.id,
    conversation_asset.expose_to_model,
    conversation_asset.filename,
    conversation_asset.content_type,
    conversation_asset.blob_id,
    conversation_blob.size
FROM conversation_asset
JOIN conversation_blob ON conversation_blob.id = conversation_asset.blob_id
WHERE conversation_asset.id = :id;

-- name: DeleteAsset
DELETE FROM conversation_asset WHERE id = :id;
