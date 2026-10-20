-- name: createAccessPointClientSecret
INSERT INTO access_point_client_secret (
    access_point_client_id,
    secret_hash,
    expires_at,
    created_at
) VALUES (
    :access_point_client_id,
    :secret_hash,
    :expires_at,
    NOW()
) RETURNING *;

-- name: GetAccessPointClientSecret
SELECT * FROM access_point_client_secret WHERE id = :id;

-- name: FindAccessPointClientSecrets
SELECT * FROM access_point_client_secret WHERE access_point_client_id = :access_point_client_id ORDER BY id ASC;

-- name: DeleteAccessPointClientSecret
DELETE FROM access_point_client_secret WHERE id = :id;

-- name: TouchAccessPointClientSecret
UPDATE access_point_client_secret SET last_used_at = :last_used_at WHERE id = :id;

-- name: AttachAccessPointClientSecret
-- Claims an unattached secret. The null condition means a secret cannot be
-- moved from one client to another, only claimed once.
UPDATE access_point_client_secret
SET access_point_client_id = :access_point_client_id
WHERE id = :id
AND access_point_client_id IS NULL
RETURNING access_point_client_secret.id;

-- name: DeleteUnattachedAccessPointClientSecrets
DELETE FROM access_point_client_secret
WHERE access_point_client_id IS NULL
AND created_at < :created_before;
