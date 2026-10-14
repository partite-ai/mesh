-- name: createMcpConnection
INSERT INTO mcp_connection (
    name,
    transport,
    updated_at,
    created_at
) VALUES (
    :name,
    :transport,
    NOW(),
    NOW()
) RETURNING id, created_at, updated_at;

-- name: createMcpConnectionHttpSettings
INSERT INTO mcp_connection_http_settings (
    connection_id,
    url,
    authentication_type,
    headers
) VALUES (
    :connection_id,
    :url,
    :authentication_type,
    :headers
) ON CONFLICT (connection_id) DO UPDATE SET
    url = :url,
    authentication_type = :authentication_type,
    headers = :headers;

-- name: updateMcpConnection
UPDATE mcp_connection
SET 
    updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :transport.IsSet
    , transport = :transport
    --endwhen
WHERE id = :id;

-- name: getMcpConnectionByID
SELECT 
    mcp_connection.id AS id,
    mcp_connection.name AS name,
    mcp_connection.transport AS transport,
    mcp_connection.created_at AS created_at,
    mcp_connection.updated_at AS updated_at,
    mcp_connection_http_settings.url AS http_url,
    mcp_connection_http_settings.authentication_type AS http_authentication_type,
    mcp_connection_http_settings.headers AS http_headers
FROM mcp_connection
LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id
WHERE mcp_connection.id = :id;

-- name: DeleteMcpConnection
DELETE FROM mcp_connection 
WHERE id = :id;

-- name: findAllMcpConnections
SELECT
    mcp_connection.id AS id,
    mcp_connection.name AS name,
    mcp_connection.transport AS transport,
    mcp_connection.created_at AS created_at,
    mcp_connection.updated_at AS updated_at,
    mcp_connection_http_settings.url AS http_url,
    mcp_connection_http_settings.authentication_type AS http_authentication_type,
    mcp_connection_http_settings.headers AS http_headers,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    mcp_connection
LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  mcp_connection.id IN (
    SELECT rowid FROM mcp_connection_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllMcpConnectionsCount
SELECT COUNT(*) FROM mcp_connection
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM mcp_connection_search(partite_search_query(:query))
  )
--endwhen
;

-- name: GetConnectionAgentCount
SELECT COUNT(DISTINCT agent.id) 
FROM mcp_connection_agent_association
INNER JOIN agent_version ON mcp_connection_agent_association.agent_version_id = agent_version.id
INNER JOIN agent ON agent_version.agent_id = agent.id
WHERE mcp_connection_id = :mcp_connection_id;
