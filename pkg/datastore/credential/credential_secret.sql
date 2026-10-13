-- name: UpsertCredentialSecret
INSERT INTO credential_secret (
    credential_id,
    role,
    value
) VALUES (
    :credential_id,
    :role,
    :value
) ON CONFLICT (credential_id, role) DO UPDATE SET
    value = :value;

-- name: GetCredentialSecret
SELECT value
FROM credential_secret
WHERE credential_id = :credential_id AND role = :role;

-- name: FindCredentialSecrets
SELECT credential_id, role, value
FROM credential_secret
WHERE credential_id = :credential_id
ORDER BY role;

-- name: DeleteCredentialSecret
DELETE FROM credential_secret
WHERE credential_id = :credential_id AND role = :role;

-- name: DeleteCredentialSecrets
DELETE FROM credential_secret
WHERE credential_id = :credential_id;
