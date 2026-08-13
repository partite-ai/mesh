-- name: CreateModelProfile
WITH provider AS MATERIALIZED (
  SELECT
    provider_type,
    provider_config,
    name
  FROM model_provider m
  WHERE m.id = :provider_id 
)
INSERT INTO model_profile (
  name,
  description,
  provider_id,
  profile_config,
  tags,
  created_at,
  updated_at
) VALUES (
  :name,
  :description,
  :provider_id,
  :profile_config,
  :tags,
  NOW(),
  NOW()
) RETURNING 
  *,
  (SELECT provider_type FROM provider) AS provider_type,
  (SELECT provider_config FROM provider) AS provider_config,
  (SELECT name FROM provider) AS provider_name
;


-- name: UpdateModelProfile
WITH provider AS MATERIALIZED (
  SELECT
    provider_type,
    provider_config,
    m.name as name
  FROM model_provider m
  INNER JOIN model_profile mp ON mp.provider_id = m.id
  WHERE mp.id = :id
)
UPDATE model_profile
SET
  updated_at = NOW()

  --when :name.IsSet
  , name = :name
  --endwhen

  --when :description.IsSet
  , description = :description
  --endwhen

  --when :profile_config.IsSet
  , profile_config = :profile_config
  --endwhen

  --when :tags.IsSet
  , tags = :tags
  --endwhen
WHERE id = :id
 RETURNING 
  *,
  (SELECT provider_type FROM provider) AS provider_type,
  (SELECT provider_config FROM provider) AS provider_config,
  (SELECT name FROM provider) AS provider_name
;

-- name: DeleteModelProfile
DELETE FROM model_profile
WHERE id = :id;

-- name: GetModelProfile
SELECT
  mp.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM model_profile mp
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE mp.id = :id;

-- name: GetModelProfilesByProvider
SELECT
  mp.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM model_profile mp
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE mp.provider_id = :provider_id;

-- name: GetModelProfileByProviderAndName
SELECT
  mp.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM model_profile mp
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE mp.provider_id = :provider_id AND mp.name = :name;

-- name: FindAllModelProfileSummaries
SELECT
    mp.id AS id,
    mp.name AS name,
    mp.description AS description,
    m.provider_type AS provider_type,
    m.name AS provider_name,
    :order_by! AS __cursor,
    lead(mp.id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    model_profile mp
INNER JOIN model_provider m ON mp.provider_id = m.id

WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  mp.id IN (
      SELECT rowid FROM model_profile_search(partite_search_query(:query))
  )
--endwhen
    
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllModelProfileSummariesCount
SELECT COUNT(*) FROM model_profile
WHERE --<when :query.IsSet
    id IN (
        SELECT rowid FROM model_profile_search(partite_search_query(:query))
    )
--endwhen
;