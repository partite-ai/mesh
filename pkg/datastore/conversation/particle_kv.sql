-- name: UpsertParticleKV
INSERT INTO particle_kv (namespace, key, value, updated_at)
VALUES (:namespace, :key, :value, NOW())
ON CONFLICT (namespace, key) DO UPDATE SET
    value = :value,
    updated_at = NOW();

-- name: GetParticleKV
SELECT value
FROM particle_kv
WHERE namespace = :namespace AND key = :key;

-- name: DeleteParticleKV
DELETE FROM particle_kv
WHERE namespace = :namespace AND key = :key;

-- name: ListParticleKVWithPrefix
SELECT key
FROM particle_kv
WHERE namespace = :namespace AND key LIKE :prefix || '%'
ORDER BY key;
