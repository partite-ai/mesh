-- name: createMcpConnectionAgentAssociationForAgentVersion
INSERT INTO mcp_connection_agent_association (
    agent_version_id, 
    mcp_connection_id,
    tool_filter,
    created_at
)
VALUES (
    :agent_version_id, 
    :mcp_connection_id,
    :tool_filter,
    NOW()
) RETURNING agent_version_id, mcp_connection_id, created_at;

-- name: copyLatestAgentVersion
INSERT INTO agent_version (
    agent_id,
    is_latest,
    ordinal,
    identity, 
    task_instructions, 
    model_complexity,
    input_message_type, 
    created_at
) SELECT
    agent_id,
    true,
    (SELECT COALESCE(MAX(ordinal)+1, 0) FROM agent_version WHERE agent_id = :agent_id),
    identity,
    task_instructions,
    model_complexity,
    input_message_type,
    NOW()
FROM 
    agent_version
WHERE
    agent_id = :agent_id AND is_latest = true
RETURNING *;

-- name: deleteMcpConnectionAgentAssociationForAgentVersion
DELETE FROM mcp_connection_agent_association
WHERE agent_version_id = :agent_version_id AND mcp_connection_id = :mcp_connection_id;

-- name: FindMcpConnectionAgentAssociationsForAgentVersion
SELECT
    *
FROM
    mcp_connection_agent_association a
WHERE
    a.agent_version_id = :agent_version_id;

-- name: SetMcpConnectionAgentAssociationToolFilter
UPDATE mcp_connection_agent_association
SET tool_filter = :tool_filter
WHERE id = :id;