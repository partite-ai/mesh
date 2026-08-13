-- name: FindMemoryValueInConversation
SELECT value FROM memory_value WHERE conversation_id = :conversation_id AND scope = :scope AND key = :key;

-- name: UpsertMemoryValue
INSERT INTO 
    memory_value(conversation_id, scope, key, value, created_at, updated_at) 
VALUES 
    (:conversation_id, :scope, :key, :value, NOW(), NOW())
ON 
    CONFLICT (conversation_id, scope, key) 
DO 
    UPDATE SET 
        value = excluded.value,
        updated_at = NOW()
    WHERE 
        memory_value.conversation_id = excluded.conversation_id AND
        memory_value.scope = excluded.scope AND
        memory_value.key = excluded.key;

-- name: ClearMemoryValueInConversation
UPDATE memory_value SET value = NULL WHERE conversation_id = :conversation_id AND scope = :scope AND key = :key;
