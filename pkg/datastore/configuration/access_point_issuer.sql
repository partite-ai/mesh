-- name: CreateAccessPointIssuer
INSERT INTO access_point_issuer (
    access_point_id,
    issuer,
    audience,
    jwks_url,
    jwks,
    created_at
) VALUES (
    :access_point_id,
    :issuer,
    :audience,
    :jwks_url,
    :jwks,
    NOW()
) RETURNING *;

-- name: FindAccessPointIssuers
SELECT * FROM access_point_issuer WHERE access_point_id = :access_point_id ORDER BY id ASC;

-- name: DeleteAccessPointIssuers
DELETE FROM access_point_issuer WHERE access_point_id = :access_point_id;
