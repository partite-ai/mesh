-- name: CreateParticleAgentAssociation
INSERT INTO particle_agent_association (
    agent_version_id,
    installed_particle_id,
    tool_filter,
    kv_scope,
    created_at,
    updated_at
) VALUES (
    :agent_version_id,
    :installed_particle_id,
    :tool_filter,
    :kvscope,
    NOW(),
    NOW()
) RETURNING id, created_at, updated_at;

-- name: GetParticleAgentAssociation
SELECT id, agent_version_id, installed_particle_id,
       tool_filter, kv_scope,
       created_at, updated_at
FROM particle_agent_association
WHERE id = :id;

-- name: UpdateParticleAgentAssociation
UPDATE particle_agent_association
SET updated_at = NOW()

    --when :tool_filter.IsSet
    , tool_filter = :tool_filter
    --endwhen

    --when :kvscope.IsSet
    , kv_scope = :kvscope
    --endwhen
WHERE id = :id
RETURNING *;

-- name: FindParticleAgentAssociationsForAgentVersion
SELECT id, agent_version_id, installed_particle_id,
       tool_filter, kv_scope,
       created_at, updated_at
FROM particle_agent_association
WHERE agent_version_id = :agent_version_id;

-- name: DeleteParticleAgentAssociation
DELETE FROM particle_agent_association WHERE id = :id;

-- name: DeleteParticleAgentAssociationsByInstalledParticle
DELETE FROM particle_agent_association
WHERE installed_particle_id = :installed_particle_id;
