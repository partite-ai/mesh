-- name: CreateTrace
INSERT INTO trace (
    conversation_id,
    snapshot_id,
    created_at
)
VALUES (:conversation_id, :snapshot_id, NOW()) RETURNING *;

-- name: FindAllTracesCount
SELECT COUNT(*) FROM trace
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM trace_search(partite_search_query(:query))
  )
--endwhen
;

-- name: DeleteTrace
DELETE FROM trace where id = :trace_id;

-- name: FindAllTraces
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!) IS NULL AS __last
FROM
    trace
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  trace.id IN (
    SELECT rowid FROM trace_search(partite_search_query(:query))
  )    
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindTraceByID
SELECT
    *
FROM
    trace
WHERE
    id = :trace_id;

-- name: FindTraceByConversationID
SELECT 
    *
FROM
    trace
WHERE
    conversation_id = :conversation_id;