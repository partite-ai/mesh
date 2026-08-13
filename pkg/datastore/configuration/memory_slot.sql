-- name: copyLatestAgentVersion
INSERT INTO agent_version (
    agent_id,
    is_latest,
    ordinal,
    identity, 
    task_instructions, 
    model_complexity,
    input_message_type, 
    created_at
) SELECT
    agent_id,
    true,
    (SELECT COALESCE(MAX(ordinal)+1, 0) FROM agent_version WHERE agent_id = :agent_id),
    identity,
    task_instructions,
    model_complexity,
    input_message_type,
    NOW()
FROM 
    agent_version
WHERE
    agent_id = :agent_id AND is_latest = true
RETURNING *;

-- name: createMemorySlotForAgentVersion
INSERT INTO memory_slot (
    agent_version_id,
    name,
    scope,
    description,
    memory_type,
    can_read,
    can_write,
    created_at,
    updated_at
) VALUES (
    :agent_version_id,
    :name,
    :scope,
    :description,
    :memory_type,
    :can_read,
    :can_write,
    NOW(),
    NOW()
) RETURNING *;

-- name: updateMemorySlot
UPDATE memory_slot
SET
    name = :name,
    scope = :scope,
    description = :description,
    memory_type = :memory_type,
    can_read = :can_read,
    can_write = :can_write,
    updated_at = NOW()
WHERE
    id = :id
RETURNING *;

-- name: GetMemorySlotsForAgentVersion
SELECT 
    *
FROM 
    memory_slot
WHERE
    agent_version_id = :agent_version_id;

-- name: deleteMemorySlotForAgentVersion
DELETE FROM memory_slot
WHERE agent_version_id = :agent_version_id AND name = :name;