-- name: createAccessPointClient
INSERT INTO access_point_client (
    access_point_id,
    client_id,
    name,
    claims,
    created_at,
    updated_at
) VALUES (
    :access_point_id,
    :client_id,
    :name,
    :claims,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateAccessPointClient
UPDATE access_point_client SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :claims.IsSet
    , claims = :claims
    --endwhen
WHERE
    id = :id
RETURNING *;

-- name: GetAccessPointClient
SELECT * FROM access_point_client WHERE id = :id;

-- name: GetAccessPointClientByClientID
SELECT * FROM access_point_client WHERE access_point_id = :access_point_id AND client_id = :client_id;

-- name: FindAccessPointClients
SELECT * FROM access_point_client WHERE access_point_id = :access_point_id ORDER BY id ASC;

-- name: DeleteAccessPointClient
DELETE FROM access_point_client WHERE id = :id;
