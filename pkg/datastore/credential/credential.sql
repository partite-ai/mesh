-- name: UpsertCredential
INSERT INTO credential (
    owner_kind,
    owner_id,
    name,
    method,
    metadata,
    token_grant,
    access_token_type,
    access_token_expiry,
    version,
    created_at,
    updated_at
) VALUES (
    :owner_kind,
    :owner_id,
    :name,
    :method,
    :metadata,
    :token_grant,
    :access_token_type,
    :access_token_expiry,
    1,
    NOW(),
    NOW()
) ON CONFLICT (owner_kind, owner_id, name) DO UPDATE SET
    method = :method,
    metadata = :metadata,
    token_grant = :token_grant,
    access_token_type = :access_token_type,
    access_token_expiry = :access_token_expiry,
    version = credential.version + 1,
    updated_at = NOW()
RETURNING *;

-- name: GetCredential
SELECT *
FROM credential
WHERE owner_kind = :owner_kind AND owner_id = :owner_id AND name = :name :lockMode!;

-- name: FindCredentials
SELECT *
FROM credential
WHERE owner_kind = :owner_kind AND owner_id = :owner_id
ORDER BY name;

-- name: SetCredentialAccessToken
UPDATE credential
SET access_token_type = :access_token_type,
    access_token_expiry = :access_token_expiry,
    version = version + 1,
    updated_at = NOW()
WHERE id = :id
RETURNING *;

-- name: DeleteCredential
DELETE FROM credential
WHERE owner_kind = :owner_kind AND owner_id = :owner_id AND name = :name;

-- name: DeleteOwnerCredentials
DELETE FROM credential
WHERE owner_kind = :owner_kind AND owner_id = :owner_id;

-- name: FindCredentialsByMethod
SELECT *
FROM credential
WHERE method = :method
ORDER BY id;
