-- name: CreateModelSet
INSERT INTO model_set (
    name,
    description,
    default_model_profile_id,
    tags,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :default_model_profile_id,
    :tags,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateModelSet
UPDATE model_set SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :default_model_profile_id.IsSet
    , default_model_profile_id = :default_model_profile_id
    --endwhen

    --when :tags.IsSet
    , tags = :tags
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteModelSet
DELETE FROM model_set
WHERE id = :id;

-- name: GetModelSet
SELECT
    *
FROM model_set
WHERE id = :id;

-- name: FindAllModelSets
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    model_set
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM model_set_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
  :limit
--endwhen


-- name: FindAllModelSetsCount
SELECT COUNT(*) FROM model_set
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM model_set_search(partite_search_query(:query))
  )
--endwhen
;
