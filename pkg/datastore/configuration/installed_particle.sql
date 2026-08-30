-- name: CreateInstalledParticle
INSERT INTO installed_particle (
    name,
    active_artifact_id,
    accepted_capabilities_json,
    kv_workspace_id,
    created_at,
    updated_at
) VALUES (
    :name,
    :active_artifact_id,
    :accepted_capabilities_json,
    :kv_workspace_id,
    NOW(),
    NOW()
) RETURNING id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at;

-- name: GetInstalledParticle
SELECT id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at
FROM installed_particle
WHERE id = :id;

-- name: GetInstalledParticleByName
SELECT id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at
FROM installed_particle
WHERE name = :name;

-- name: FindAllInstalledParticles
SELECT
    id,
    name,
    active_artifact_id,
    accepted_capabilities_json,
    kv_workspace_id,
    created_at,
    updated_at,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    installed_particle
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM installed_particle_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllInstalledParticlesCount
SELECT COUNT(*) FROM installed_particle
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM installed_particle_search(partite_search_query(:query))
  )
--endwhen
;

-- name: UpdateInstalledParticle
UPDATE installed_particle
SET updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :active_artifact_id.IsSet
    , active_artifact_id = :active_artifact_id
    --endwhen

    --when :accepted_capabilities_json.IsSet
    , accepted_capabilities_json = :accepted_capabilities_json
    --endwhen

    --when :kv_workspace_id.IsSet
    , kv_workspace_id = :kv_workspace_id
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteInstalledParticle
DELETE FROM installed_particle WHERE id = :id;

-- name: GetInstalledParticleAgentCount
SELECT COUNT(DISTINCT agent.id)
FROM particle_agent_association
INNER JOIN agent_version ON particle_agent_association.agent_version_id = agent_version.id
INNER JOIN agent ON agent_version.agent_id = agent.id
WHERE installed_particle_id = :installed_particle_id;
