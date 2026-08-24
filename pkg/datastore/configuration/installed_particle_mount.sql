-- name: CreateInstalledParticleMount
INSERT INTO installed_particle_mount (
    installed_particle_id,
    mount_name,
    workspace_id,
    created_at,
    updated_at
) VALUES (
    :installed_particle_id,
    :mount_name,
    :workspace_id,
    NOW(),
    NOW()
) RETURNING id, created_at, updated_at;

-- name: GetInstalledParticleMount
SELECT id, installed_particle_id, mount_name, workspace_id, created_at, updated_at
FROM installed_particle_mount
WHERE id = :id;

-- name: UpdateInstalledParticleMount
UPDATE installed_particle_mount
SET updated_at = NOW()

    --when :workspace_id.IsSet
    , workspace_id = :workspace_id
    --endwhen
WHERE id = :id
RETURNING *;

-- name: FindInstalledParticleMountsForInstall
SELECT id, installed_particle_id, mount_name, workspace_id, created_at, updated_at
FROM installed_particle_mount
WHERE installed_particle_id = :installed_particle_id
ORDER BY mount_name;

-- name: FindInstalledParticleMountsByWorkspace
SELECT id, installed_particle_id, mount_name, workspace_id, created_at, updated_at
FROM installed_particle_mount
WHERE workspace_id = :workspace_id;

-- name: DeleteInstalledParticleMount
DELETE FROM installed_particle_mount WHERE id = :id;

-- name: DeleteInstalledParticleMountsForInstall
DELETE FROM installed_particle_mount
WHERE installed_particle_id = :installed_particle_id;
