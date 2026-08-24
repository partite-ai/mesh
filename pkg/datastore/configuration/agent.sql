-- name: CreateAgent
INSERT INTO agent(
    name, 
    description,
    tags,
    created_at,
    updated_at
)
VALUES (:name, :description, :tags, NOW(), NOW()) RETURNING *;

-- name: UpdateAgent
UPDATE agent SET 
    updated_at = NOW()

    --when :name.IsSet
    ,name = :name
    --endwhen

    --when :description.IsSet
    ,description = :description
    --endwhen

    --when :tags.IsSet
    ,tags = :tags
    --endwhen
WHERE 
    id = :id
RETURNING *;

-- name: GetAgent
SELECT 
    *
FROM
    agent
WHERE
    id = :id;

-- name: FindAllAgents
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    agent
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM agent_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllAgentsCount
SELECT COUNT(*) FROM agent
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM agent_search(partite_search_query(:query))
  )
--endwhen
;

-- name: DeleteAgent
DELETE FROM agent
WHERE
    id = :agent_id;

-- name: FindMeshAgentCount
SELECT COUNT(DISTINCT m.id) as count
FROM mesh m
INNER JOIN mesh_version mv ON mv.mesh_id = m.id
WHERE EXISTS (
    SELECT 1 FROM input i
    INNER JOIN agent_version av ON av.id = i.agent_version_id
    WHERE i.mesh_version_id = mv.id
    AND av.agent_id = :agent_id
)
OR EXISTS (
    SELECT 1 FROM link l
    INNER JOIN agent_version av ON av.id = l.from_agent_version_id OR av.id = l.to_agent_version_id
    WHERE l.mesh_version_id = mv.id
    AND av.agent_id = :agent_id
);
