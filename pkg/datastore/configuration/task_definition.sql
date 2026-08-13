-- name: CreateTaskDefinition
INSERT INTO task_definition (
    name,
    description,
    input_message_type,
    output_message_type,
    created_at,
    updated_at
) VALUES (
    :name,
    :description,
    :input_message_type,
    :output_message_type,
    NOW(),
    NOW()
) RETURNING *;

-- name: GetTaskDefinition
SELECT id, name, description, input_message_type, output_message_type, created_at, updated_at
FROM task_definition
WHERE id = :id;

-- name: GetTaskDefinitionByName
SELECT id, name, description, input_message_type, output_message_type, created_at, updated_at
FROM task_definition
WHERE name = :name;

-- name: FindTaskDefinitionsForAgentVersion
SELECT
    task_definition.id,
    task_definition.name,
    task_definition.description,
    task_definition.input_message_type,
    task_definition.output_message_type,
    task_definition.created_at,
    task_definition.updated_at
FROM task_agent_association
INNER JOIN task_definition ON task_agent_association.task_definition_id = task_definition.id
WHERE task_agent_association.agent_version_id = :agent_version_id;

-- name: FindAllTaskDefinitions
SELECT
    id,
    name,
    description,
    input_message_type,
    output_message_type,
    created_at,
    updated_at,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    task_definition
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  name LIKE '%' || :query || '%'
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllTaskDefinitionsCount
SELECT COUNT(*) FROM task_definition
WHERE --<when :query.IsSet
  name LIKE '%' || :query || '%'
--endwhen
;

-- name: UpdateTaskDefinition
UPDATE task_definition
SET updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :input_message_type.IsSet
    , input_message_type = :input_message_type
    --endwhen

    --when :output_message_type.IsSet
    , output_message_type = :output_message_type
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteTaskDefinition
DELETE FROM task_definition WHERE id = :id;

-- name: GetTaskDefinitionAgentCount
SELECT COUNT(DISTINCT agent.id)
FROM task_agent_association
INNER JOIN agent_version ON task_agent_association.agent_version_id = agent_version.id
INNER JOIN agent ON agent_version.agent_id = agent.id
WHERE task_definition_id = :task_definition_id;
