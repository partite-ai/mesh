-- name: CreateTaskAgentAssociation
INSERT INTO task_agent_association (
    agent_version_id,
    task_definition_id,
    created_at,
    updated_at
) VALUES (
    :agent_version_id,
    :task_definition_id,
    NOW(),
    NOW()
) RETURNING id, created_at, updated_at;

-- name: GetTaskAgentAssociation
SELECT id, agent_version_id, task_definition_id, created_at, updated_at
FROM task_agent_association
WHERE id = :id;

-- name: FindTaskAgentAssociationsForAgentVersion
SELECT id, agent_version_id, task_definition_id, created_at, updated_at
FROM task_agent_association
WHERE agent_version_id = :agent_version_id;

-- name: DeleteTaskAgentAssociation
DELETE FROM task_agent_association WHERE id = :id;

-- name: DeleteTaskAgentAssociationsByTaskDefinition
DELETE FROM task_agent_association
WHERE task_definition_id = :task_definition_id;
