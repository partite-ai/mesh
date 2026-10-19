-- name: CreateAccessPoint
INSERT INTO access_point (
    name,
    description,
    tags,
    authorization_server_url,
    client_token_lifetime_seconds,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :tags,
    :authorization_server_url,
    :client_token_lifetime_seconds,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateAccessPoint
UPDATE access_point SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :tags.IsSet
    , tags = :tags
    --endwhen

    --when :authorization_server_url.IsSet
    , authorization_server_url = :authorization_server_url
    --endwhen

    --when :client_token_lifetime_seconds.IsSet
    , client_token_lifetime_seconds = :client_token_lifetime_seconds
    --endwhen
WHERE
    id = :id
RETURNING *;

-- name: GetAccessPoint
SELECT * FROM access_point WHERE id = :id;

-- name: DeleteAccessPoint
DELETE FROM access_point WHERE id = :id;

-- name: FindAccessPointIDs
SELECT id FROM access_point ORDER BY id ASC;

-- name: LockAccessPoint
UPDATE access_point SET updated_at = updated_at WHERE id = :id;

-- name: FindAllAccessPointsCount
SELECT COUNT(*) FROM access_point
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM access_point_search(partite_search_query(:query))
  )
--endwhen
;

-- name: FindAllAccessPoints
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!) IS NULL AS __last
FROM
    access_point
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM access_point_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;
