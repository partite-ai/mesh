-- name: CreateSkillAgentAssociation
INSERT INTO skill_agent_association (
    agent_version_id,
    skill_id,
    created_at,
    updated_at
) VALUES (
    :agent_version_id,
    :skill_id,
    NOW(),
    NOW()
) RETURNING id, created_at, updated_at;

-- name: GetSkillAgentAssociation
SELECT id, agent_version_id, skill_id, created_at, updated_at
FROM skill_agent_association
WHERE id = :id;

-- name: FindSkillAgentAssociationsForAgentVersion
SELECT id, agent_version_id, skill_id, created_at, updated_at
FROM skill_agent_association
WHERE agent_version_id = :agent_version_id;

-- name: DeleteSkillAgentAssociation
DELETE FROM skill_agent_association WHERE id = :id;
