-- name: Upsert
INSERT INTO workspace_kv (namespace, key, value, updated_at)
VALUES (:namespace, :key, :value, NOW())
ON CONFLICT (namespace, key) DO UPDATE SET
    value = :value,
    updated_at = NOW();

-- name: Get
SELECT value
FROM workspace_kv
WHERE namespace = :namespace AND key = :key;

-- name: Delete
DELETE FROM workspace_kv
WHERE namespace = :namespace AND key = :key;

-- name: ListWithPrefix
SELECT key
FROM workspace_kv
WHERE namespace = :namespace AND key LIKE :prefix || '%'
ORDER BY key;

-- name: DeleteByNamespacePrefix
DELETE FROM workspace_kv
WHERE namespace LIKE :namespace_prefix || '%';
