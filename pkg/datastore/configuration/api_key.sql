-- name: createApiKey
INSERT INTO api_key(
    name,
    description,
    kid,
    secret_hash,
    scopes,
    created_at,
    updated_at
)
VALUES (:name, :description, :kid, :secret_hash, :scopes, NOW(), NOW()) RETURNING *;


-- name: UpdateApiKey
UPDATE api_key SET
    updated_at = NOW()

    --when :name.IsSet
    ,name = :name
    --endwhen

    --when :description.IsSet
    ,description = :description
    --endwhen

    --when :scopes.IsSet
    ,scopes = :scopes
    --endwhen
WHERE
    id = :id
RETURNING *;

-- name: FindAllApiKeysCount
SELECT COUNT(*) FROM api_key
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM api_key_search(partite_search_query(:query))
  )
--endwhen
;

-- name: FindAllApiKeys
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    api_key
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM api_key_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: DeleteApiKey
DELETE FROM api_key
WHERE
    id = :id
RETURNING *;

-- name: GetApiKeyByKid
SELECT * FROM api_key WHERE kid = :kid;

-- name: GetApiKey
SELECT * FROM api_key WHERE id = :id;