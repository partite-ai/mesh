-- name: CreateAccessPointClientRedirectUri
INSERT INTO access_point_client_redirect_uri (
    access_point_client_id,
    uri,
    created_at
) VALUES (
    :access_point_client_id,
    :uri,
    NOW()
) RETURNING *;

-- name: FindAccessPointClientRedirectUris
SELECT * FROM access_point_client_redirect_uri WHERE access_point_client_id = :access_point_client_id ORDER BY id ASC;

-- name: DeleteAccessPointClientRedirectUris
DELETE FROM access_point_client_redirect_uri WHERE access_point_client_id = :access_point_client_id;
