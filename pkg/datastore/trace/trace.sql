-- name: CreateTrace
INSERT INTO trace (
    conversation_id,
    snapshot_id,
    created_at,
    last_activity_at
)
VALUES (:conversation_id, :snapshot_id, :created_at, :created_at) RETURNING *;

-- name: FindAllTracesCount
SELECT COUNT(*) FROM trace
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM trace_search(partite_search_query(:query))
  )
AND --+when :mesh_id.IsSet
  trace.snapshot_id IN (
    SELECT id FROM trace_snapshot WHERE mesh_id = :mesh_id
  )
AND --+when :mesh_version_id.IsSet
  trace.snapshot_id IN (
    SELECT id FROM trace_snapshot WHERE mesh_version_id = :mesh_version_id
  )
AND --+when :created_after.IsSet
  trace.created_at >= :created_after
AND --+when :created_before.IsSet
  trace.created_at <= :created_before
AND --+when :request_status.IsSet
  trace.id IN (
    SELECT trace_id FROM trace_request WHERE status = :request_status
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
AND --+when :mesh_id.IsSet
  trace.snapshot_id IN (
    SELECT id FROM trace_snapshot WHERE mesh_id = :mesh_id
  )
AND --+when :mesh_version_id.IsSet
  trace.snapshot_id IN (
    SELECT id FROM trace_snapshot WHERE mesh_version_id = :mesh_version_id
  )
AND --+when :created_after.IsSet
  trace.created_at >= :created_after
AND --+when :created_before.IsSet
  trace.created_at <= :created_before
AND --+when :request_status.IsSet
  trace.id IN (
    SELECT trace_id FROM trace_request WHERE status = :request_status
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
-- name: DeleteIdleTraces
-- Deletes up to :limit idle traces, the longest idle first. A trace is idle
-- when it was started before :idle_since and no request was added to it
-- since.
DELETE FROM trace
WHERE id IN (
    SELECT id FROM trace
    WHERE last_activity_at < :idle_since
    ORDER BY last_activity_at
    LIMIT :limit
);
-- name: FindTraceCostTotal
SELECT t.id AS trace_id,
       SUM(CASE WHEN mt.cost_total >= -1.7976931348623157e308
                     AND mt.cost_total <= 1.7976931348623157e308
                THEN mt.cost_total ELSE NULL END) AS cost_total
FROM trace t
LEFT JOIN trace_request r ON r.trace_id = t.id
LEFT JOIN trace_hop h ON h.trace_request_id = r.id
LEFT JOIN trace_message m ON m.hop_id = h.id
LEFT JOIN trace_model mt ON mt.id = (
  SELECT MAX(mt2.id) FROM trace_model mt2 WHERE mt2.trace_message_id = m.id
)
WHERE t.id = :trace_id
GROUP BY t.id;
