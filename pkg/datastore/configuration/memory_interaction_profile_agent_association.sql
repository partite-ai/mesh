-- name: CreateMemoryInteractionProfileAgentAssociation
INSERT INTO memory_interaction_profile_agent_association (
    agent_version_id,
    memory_interaction_profile_id,
    created_at,
    updated_at
) VALUES (
    :agent_version_id,
    :memory_interaction_profile_id,
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteMemoryInteractionProfileAgentAssociation
DELETE FROM memory_interaction_profile_agent_association WHERE id = :id;

-- name: DeleteMemoryInteractionProfileAgentAssociationsForAgentVersion
DELETE FROM memory_interaction_profile_agent_association
WHERE agent_version_id = :agent_version_id;

-- name: DeleteMemoryInteractionProfileAgentAssociationsByProfile
DELETE FROM memory_interaction_profile_agent_association
WHERE memory_interaction_profile_id = :memory_interaction_profile_id;

-- name: FindMemoryInteractionProfileAgentAssociationsForAgentVersion
SELECT * FROM memory_interaction_profile_agent_association
WHERE agent_version_id = :agent_version_id
ORDER BY created_at ASC;

-- name: FindMemoryInteractionProfilesForAgentVersion
SELECT mip.*
FROM memory_interaction_profile mip
INNER JOIN memory_interaction_profile_agent_association a
    ON a.memory_interaction_profile_id = mip.id
WHERE a.agent_version_id = :agent_version_id
ORDER BY mip.name ASC;
