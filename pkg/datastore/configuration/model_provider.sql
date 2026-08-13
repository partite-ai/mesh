-- name: CreateModelProvider
INSERT INTO model_provider (
  name,
  description,
  provider_type,
  provider_config,
  tags,
  created_at,
  updated_at
) VALUES (
  :name,
  :description,
  :provider_type,
  :provider_config,
  :tags,
  NOW(),
  NOW()
) RETURNING *;


-- name: UpdateModelProvider
UPDATE model_provider
SET
  updated_at = NOW()

  --when :name.IsSet
  , name = :name
  --endwhen

  --when :description.IsSet
  , description = :description
  --endwhen

  --when :provider_config.IsSet
  , provider_config = :provider_config
  --endwhen

  --when :tags.IsSet
  , tags = :tags
  --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteModelProvider
DELETE FROM model_provider
WHERE id = :id;

-- name: GetModelProvider
SELECT
  *
FROM model_provider
WHERE id = :id;

-- name: FindAllModelProviders
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    model_provider
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM model_provider_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen 
;

-- name: FindAllModelProvidersCount
SELECT COUNT(*) FROM model_provider
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM model_provider_search(partite_search_query(:query))
  )
--endwhen
;