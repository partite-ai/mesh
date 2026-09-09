-- name: CreateConversation
INSERT INTO
    conversation(mesh_id, mesh_version_id, external_id, tags, notification_channel_id, created_at, updated_at)
VALUES
    (:mesh_id, :mesh_version_id, :external_id, :tags, :notification_channel_id, NOW(), NOW()) RETURNING *;

-- name: GetConversation
SELECT * FROM conversation WHERE id = :id;

-- name: GetConversationByExternalID
SELECT * FROM conversation WHERE external_id = :external_id;
