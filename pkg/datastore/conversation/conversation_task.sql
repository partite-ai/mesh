-- name: CreateConversationTask
INSERT INTO 
    conversation_task(conversation_id, tool_id, input, created_at, updated_at)
VALUES 
    (:conversation_id, :tool_id, :input, NOW(), NOW()) RETURNING *;
