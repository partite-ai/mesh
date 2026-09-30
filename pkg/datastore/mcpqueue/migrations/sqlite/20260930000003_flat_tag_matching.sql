-- +goose Up

-- Tags become a flat array of "name=value" strings rather than an array of
-- objects. The comparison is registered as partite_json_array_contains on this
-- side and created as an inlineable SQL function on Postgres, so one SQL text
-- works on both.
--
-- Rewrite the tags already queued. A message written in the old shape would match
-- nothing under the new predicate, and its tool call would wait for a relay that
-- can never claim it.
UPDATE mcp_queue_request
SET tags = COALESCE((
    SELECT json_group_array(
        replace(replace(json_extract(value, '$.name'), '\', '\\'), '=', '\=') || '=' || COALESCE(json_extract(value, '$.value'), '')
    )
    FROM json_each(mcp_queue_request.tags)
), '[]')
WHERE json_valid(tags) AND json_array_length(tags) > 0;

-- +goose Down

UPDATE mcp_queue_request SET tags = '[]';
