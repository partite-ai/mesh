-- name: createWebhookDestination
INSERT INTO
    webhook_destination (
      name,
      description,
      external_id,
      mesh_id,
      route_id,
      mesh_version_label,
      input_name,
      created_at,
      updated_at  
    ) VALUES (
      :name,
      :description,
      :external_id,
      :mesh_id,
      :route_id,
      :mesh_version_label,
      :input_name,
      NOW(),
      NOW()
    ) RETURNING *;


-- name: DeleteWebhookDestination
DELETE FROM
    webhook_destination
WHERE
    id = :id;

-- name: UpdateWebhookDestination
UPDATE webhook_destination SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :mesh_id.IsSet
    , mesh_id = :mesh_id
    --endwhen

    --when :route_id.IsSet
    , route_id = :route_id
    --endwhen

    --when :mesh_version_label.IsSet
    , mesh_version_label = :mesh_version_label
    --endwhen

    --when :input_name.IsSet
    , input_name = :input_name
    --endwhen
WHERE
    id = :id
RETURNING *;

-- name: GetWebhookDestinationByExternalID
SELECT * FROM
    webhook_destination
WHERE
    external_id = :external_id;

-- name: GetWebhookDestination
SELECT * FROM
    webhook_destination
WHERE
    id = :id;

-- name: FindAllWebhookDestinationsCount
SELECT COUNT(*) FROM webhook_destination
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM webhook_destination_search(partite_search_query(:query))
  )
--endwhen
;

-- name: FindAllWebhookDestinations
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    webhook_destination
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM webhook_destination_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;