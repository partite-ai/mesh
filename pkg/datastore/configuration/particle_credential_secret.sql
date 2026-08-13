-- name: UpsertParticleCredentialSecret
INSERT INTO particle_credential_secret (
    installed_particle_id,
    name,
    role,
    value,
    created_at,
    updated_at
) VALUES (
    :installed_particle_id,
    :name,
    :role,
    :value,
    NOW(),
    NOW()
) ON CONFLICT (installed_particle_id, name, role) DO UPDATE SET
    value = :value,
    updated_at = NOW();

-- name: GetParticleCredentialSecret
SELECT value
FROM particle_credential_secret
WHERE installed_particle_id = :installed_particle_id
  AND name = :name
  AND role = :role;

-- name: FindParticleCredentialSecrets
SELECT id, installed_particle_id, name, role, value, created_at, updated_at
FROM particle_credential_secret
WHERE installed_particle_id = :installed_particle_id
  AND name = :name
ORDER BY role;

-- name: DeleteParticleCredentialSecret
DELETE FROM particle_credential_secret
WHERE installed_particle_id = :installed_particle_id
  AND name = :name
  AND role = :role;

-- name: DeleteAllParticleCredentialSecrets
DELETE FROM particle_credential_secret
WHERE installed_particle_id = :installed_particle_id
  AND name = :name;
