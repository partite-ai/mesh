-- name: CreateEmbeddingProfile
WITH provider AS MATERIALIZED (
  SELECT
    provider_type,
    provider_config,
    name
  FROM model_provider m
  WHERE m.id = :provider_id
)
INSERT INTO embedding_profile (
  name,
  description,
  provider_id,
  profile_config,
  dimensions,
  created_at,
  updated_at
) VALUES (
  :name,
  :description,
  :provider_id,
  :profile_config,
  :dimensions,
  NOW(),
  NOW()
) RETURNING
  *,
  (SELECT provider_type FROM provider) AS provider_type,
  (SELECT provider_config FROM provider) AS provider_config,
  (SELECT name FROM provider) AS provider_name
;

-- name: UpdateEmbeddingProfile
WITH provider AS MATERIALIZED (
  SELECT
    provider_type,
    provider_config,
    m.name as name
  FROM model_provider m
  INNER JOIN embedding_profile ep ON ep.provider_id = m.id
  WHERE ep.id = :id
)
UPDATE embedding_profile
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

  --when :dimensions.IsSet
  , dimensions = :dimensions
  --endwhen

WHERE id = :id
 RETURNING
  *,
  (SELECT provider_type FROM provider) AS provider_type,
  (SELECT provider_config FROM provider) AS provider_config,
  (SELECT name FROM provider) AS provider_name
;

-- name: DeleteEmbeddingProfile
DELETE FROM embedding_profile
WHERE id = :id;

-- name: GetEmbeddingProfile
SELECT
  ep.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM embedding_profile ep
INNER JOIN model_provider m ON ep.provider_id = m.id
WHERE ep.id = :id;

-- name: GetEmbeddingProfilesByProvider
SELECT
  ep.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM embedding_profile ep
INNER JOIN model_provider m ON ep.provider_id = m.id
WHERE ep.provider_id = :provider_id;

-- name: GetEmbeddingProfileByProviderAndName
SELECT
  ep.*,
  m.provider_type AS provider_type,
  m.provider_config AS provider_config,
  m.name AS provider_name
FROM embedding_profile ep
INNER JOIN model_provider m ON ep.provider_id = m.id
WHERE ep.provider_id = :provider_id AND ep.name = :name;

-- name: FindAllEmbeddingProfileSummaries
SELECT
    ep.id AS id,
    ep.name AS name,
    ep.description AS description,
    m.provider_type AS provider_type,
    m.name AS provider_name,
    ep.dimensions AS dimensions,
    :order_by! AS __cursor,
    lead(ep.id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    embedding_profile ep
INNER JOIN model_provider m ON ep.provider_id = m.id

WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  ep.id IN (
      SELECT rowid FROM embedding_profile_search(partite_search_query(:query))
  )
--endwhen

ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllEmbeddingProfileSummariesCount
SELECT COUNT(*) FROM embedding_profile
WHERE --<when :query.IsSet
    id IN (
        SELECT rowid FROM embedding_profile_search(partite_search_query(:query))
    )
--endwhen
;
