-- name: CreateMemoryStore
INSERT INTO memory_store (
    name,
    description,
    ingest_conversations,
    index_conversation_messages,
    embedding_profile_id,
    user_name_tag_key,
    extract_interval_seconds,
    consolidate_interval_seconds,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :ingest_conversations,
    :index_conversation_messages,
    :embedding_profile_id,
    :user_name_tag_key,
    :extract_interval_seconds,
    :consolidate_interval_seconds,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateMemoryStore
UPDATE memory_store
SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :ingest_conversations.IsSet
    , ingest_conversations = :ingest_conversations
    --endwhen

    --when :index_conversation_messages.IsSet
    , index_conversation_messages = :index_conversation_messages
    --endwhen

    --when :embedding_profile_id.IsSet
    , embedding_profile_id = :embedding_profile_id
    --endwhen

    --when :user_name_tag_key.IsSet
    , user_name_tag_key = :user_name_tag_key
    --endwhen

    --when :extract_interval_seconds.IsSet
    , extract_interval_seconds = :extract_interval_seconds
    --endwhen

    --when :consolidate_interval_seconds.IsSet
    , consolidate_interval_seconds = :consolidate_interval_seconds
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteMemoryStore
DELETE FROM memory_store WHERE id = :id RETURNING *;

-- name: GetMemoryStore
SELECT * FROM memory_store WHERE id = :id;

-- name: GetMemoryStoreByName
SELECT * FROM memory_store WHERE name = :name;

-- name: GetMemoryStoreForMesh
SELECT ms.*
FROM memory_store ms
INNER JOIN mesh m ON m.memory_store_id = ms.id
WHERE m.id = :mesh_id;

-- name: FindAllMemoryStores
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    memory_store
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM memory_store_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllMemoryStoresCount
SELECT COUNT(*) FROM memory_store
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM memory_store_search(partite_search_query(:query))
  )
--endwhen
;
