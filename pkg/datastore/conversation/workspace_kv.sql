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
-- The prefix is compared as it is, not as a LIKE pattern, so a % or _ in it is
-- matched as itself, and case is not ignored.
SELECT key
FROM workspace_kv
WHERE namespace = :namespace AND substr(key, 1, length(:prefix)) = :prefix
ORDER BY key;

-- name: DeleteGlobalByWorkspaceID
-- Deletes the values of a globally scoped workspace. The values a
-- conversation-scoped workspace keeps in each conversation are left for the
-- conversation's deletion, since the conversation may still refer to them.
DELETE FROM workspace_kv
WHERE workspace_id = :workspace_id AND conversation_id IS NULL;

-- name: DeleteByConversationID
-- Deletes the values of every conversation-scoped workspace in a
-- conversation.
DELETE FROM workspace_kv
WHERE conversation_id = :conversation_id;
