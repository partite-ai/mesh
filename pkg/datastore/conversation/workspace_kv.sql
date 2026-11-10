-- name: Upsert
INSERT INTO workspace_kv (namespace, key, value, workspace_id, conversation_id, updated_at)
VALUES (:namespace, :key, :value, :workspace_id, :conversation_id, NOW())
ON CONFLICT (namespace, key) DO UPDATE SET
    value = :value,
    updated_at = NOW();

-- name: Get
SELECT value
FROM workspace_kv
WHERE namespace = :namespace AND key = :key;

-- name: Delete
DELETE FROM workspace_kv
WHERE namespace = :namespace AND key = :key;

-- name: ListWithPrefix
SELECT key
FROM workspace_kv
WHERE namespace = :namespace AND key LIKE :prefix || '%'
ORDER BY key;

-- name: DeleteByWorkspaceID
-- Deletes a workspace's values, in every conversation.
DELETE FROM workspace_kv
WHERE workspace_id = :workspace_id;

-- name: DeleteByConversationID
-- Deletes the values of every conversation-scoped workspace in a
-- conversation.
DELETE FROM workspace_kv
WHERE conversation_id = :conversation_id;
