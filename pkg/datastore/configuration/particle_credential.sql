-- name: UpsertParticleCredential
INSERT INTO particle_credential (
    installed_particle_id,
    name,
    method_name,
    metadata_json,
    created_at,
    updated_at
) VALUES (
    :installed_particle_id,
    :name,
    :method_name,
    :metadata_json,
    NOW(),
    NOW()
) ON CONFLICT (installed_particle_id, name) DO UPDATE SET
    method_name = :method_name,
    metadata_json = :metadata_json,
    updated_at = NOW()
RETURNING id, installed_particle_id, name, method_name, metadata_json, created_at, updated_at;

-- name: GetParticleCredential
SELECT id, installed_particle_id, name, method_name, metadata_json, created_at, updated_at
FROM particle_credential
WHERE installed_particle_id = :installed_particle_id AND name = :name;

-- name: GetParticleCredentialByID
SELECT id, installed_particle_id, name, method_name, metadata_json, created_at, updated_at
FROM particle_credential
WHERE id = :id;

-- name: FindParticleCredentials
SELECT id, installed_particle_id, name, method_name, metadata_json, created_at, updated_at
FROM particle_credential
WHERE installed_particle_id = :installed_particle_id
ORDER BY name;

-- name: DeleteParticleCredential
DELETE FROM particle_credential
WHERE installed_particle_id = :installed_particle_id AND name = :name;

-- name: DeleteAllParticleCredentials
DELETE FROM particle_credential
WHERE installed_particle_id = :installed_particle_id;
