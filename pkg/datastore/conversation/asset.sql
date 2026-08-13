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