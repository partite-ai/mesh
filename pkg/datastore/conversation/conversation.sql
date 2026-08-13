-- name: CreateConversation
INSERT INTO 
    conversation(mesh_id, mesh_version_id, created_at, updated_at) 
VALUES 
    (:mesh_id, :mesh_version_id, NOW(), NOW()) RETURNING *;

-- name: GetConversation
SELECT * FROM conversation WHERE id = :id;
