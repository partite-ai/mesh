-- name: CreateMemoryInteractionProfile
INSERT INTO memory_interaction_profile (
    name,
    description,
    conversation_history,
    context_injections,
    query_tools,
    write_tools,
    allow_expansion,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :conversation_history,
    :context_injections,
    :query_tools,
    :write_tools,
    :allow_expansion,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateMemoryInteractionProfile
UPDATE memory_interaction_profile
SET
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :conversation_history.IsSet
    , conversation_history = :conversation_history
    --endwhen

    --when :context_injections.IsSet
    , context_injections = :context_injections
    --endwhen

    --when :query_tools.IsSet
    , query_tools = :query_tools
    --endwhen

    --when :write_tools.IsSet
    , write_tools = :write_tools
    --endwhen

    --when :allow_expansion.IsSet
    , allow_expansion = :allow_expansion
    --endwhen

WHERE id = :id
RETURNING *;

-- name: DeleteMemoryInteractionProfile
DELETE FROM memory_interaction_profile WHERE id = :id;

-- name: GetMemoryInteractionProfile
SELECT * FROM memory_interaction_profile WHERE id = :id;

-- name: GetMemoryInteractionProfileByName
SELECT * FROM memory_interaction_profile WHERE name = :name;

-- name: FindAllMemoryInteractionProfiles
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    memory_interaction_profile
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM memory_interaction_profile_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllMemoryInteractionProfilesCount
SELECT COUNT(*) FROM memory_interaction_profile
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM memory_interaction_profile_search(partite_search_query(:query))
  )
--endwhen
;
