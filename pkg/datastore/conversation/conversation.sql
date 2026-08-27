-- name: CreateConversation
INSERT INTO
    conversation(mesh_id, mesh_version_id, external_id, tags, created_at, updated_at)
VALUES
    (:mesh_id, :mesh_version_id, :external_id, :tags, NOW(), NOW()) RETURNING *;

-- name: GetConversation
SELECT * FROM conversation WHERE id = :id;

-- name: GetConversationByExternalID
SELECT * FROM conversation WHERE external_id = :external_id;
