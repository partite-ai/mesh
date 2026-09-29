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

-- name: createMcpConnectionStdioSettings
INSERT INTO mcp_connection_stdio_settings (
    connection_id,
    command,
    arguments,
    environment
) VALUES (
    :connection_id,
    :command,
    :arguments,
    :environment
) ON CONFLICT (connection_id) DO UPDATE SET
    command = :command,
    arguments = :arguments,
    environment = :environment;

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
    mcp_connection_http_settings.headers AS http_headers,
    mcp_connection_stdio_settings.command AS stdio_command,
    mcp_connection_stdio_settings.arguments AS stdio_arguments,
    mcp_connection_stdio_settings.environment AS stdio_environment
FROM mcp_connection
LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id
LEFT JOIN mcp_connection_stdio_settings ON mcp_connection.id = mcp_connection_stdio_settings.connection_id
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
    mcp_connection_stdio_settings.command AS stdio_command,
    mcp_connection_stdio_settings.arguments AS stdio_arguments,
    mcp_connection_stdio_settings.environment AS stdio_environment,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    mcp_connection
LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id
LEFT JOIN mcp_connection_stdio_settings ON mcp_connection.id = mcp_connection_stdio_settings.connection_id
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

-- name: SetMcpConnectionOAuthClient
INSERT INTO mcp_connection_oauth_client (
    connection_id,
    client_id,
    client_secret,
    client_expiry,
    scopes,
    token_url
) VALUES (
    :connection_id,
    :client_id,
    :client_secret,
    :client_expiry,
    :scopes,
    :token_url
) ON CONFLICT (connection_id) DO UPDATE SET
    client_id = :client_id,
    client_secret = :client_secret,
    client_expiry = :client_expiry,
    scopes = :scopes,
    token_url = :token_url;

-- name: GetMcpConnectionOAuthClient
SELECT 
    client_id,
    client_secret,
    client_expiry,
    scopes,
    token_url
FROM mcp_connection_oauth_client
WHERE connection_id = :connection_id;

-- name: SetMcpConnectionOAuthTokens
INSERT INTO mcp_connection_oauth_tokens (
    connection_id,
    access_token,
    refresh_token,
    access_token_expiry
) VALUES (
    :connection_id,
    :access_token,
    :refresh_token,
    :access_token_expiry
) ON CONFLICT (connection_id) DO UPDATE SET
    access_token = :access_token,
    refresh_token = :refresh_token,
    access_token_expiry = :access_token_expiry;

-- name: GetMcpConnectionOAuthTokens
SELECT 
    access_token,
    refresh_token,
    access_token_expiry
FROM mcp_connection_oauth_tokens
WHERE connection_id = :connection_id;

-- name: SetMcpConnectionBasicCredentials
INSERT INTO mcp_connection_basic_credentials (
    connection_id,
    "user",
    password
) VALUES (
    :connection_id,
    :user,
    :password
) ON CONFLICT (connection_id) DO UPDATE SET
    "user" = :user,
    password = :password;

-- name: GetMcpConnectionBasicCredentials
SELECT 
    "user",
    password
FROM mcp_connection_basic_credentials
WHERE connection_id = :connection_id;

-- name: SetMcpConnectionHeaderCredentials
INSERT INTO mcp_connection_header_credentials (
    connection_id,
    name,
    value
) VALUES (
    :connection_id,
    :name,
    :value
) ON CONFLICT (connection_id) DO UPDATE SET
    name = :name,
    value = :value;

-- name: GetMcpConnectionHeaderCredentials
SELECT 
    name,
    value
FROM mcp_connection_header_credentials
WHERE connection_id = :connection_id;


-- name: GetConnectionAgentCount
SELECT COUNT(DISTINCT agent.id) 
FROM mcp_connection_agent_association
INNER JOIN agent_version ON mcp_connection_agent_association.agent_version_id = agent_version.id
INNER JOIN agent ON agent_version.agent_id = agent.id
WHERE mcp_connection_id = :mcp_connection_id;