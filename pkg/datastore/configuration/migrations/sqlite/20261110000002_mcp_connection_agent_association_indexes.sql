-- +goose Up

-- Every mesh build reads each agent version's connections, and a new agent
-- version copies its predecessor's. Counting a connection's agents, and the
-- check that refuses to delete a connection an agent still has, look rows up
-- by the connection.
CREATE INDEX IF NOT EXISTS idx_mcp_connection_agent_association_agent_version_id
    ON mcp_connection_agent_association (agent_version_id, mcp_connection_id);
CREATE INDEX IF NOT EXISTS idx_mcp_connection_agent_association_mcp_connection_id
    ON mcp_connection_agent_association (mcp_connection_id);

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_connection_agent_association_mcp_connection_id;
DROP INDEX IF EXISTS idx_mcp_connection_agent_association_agent_version_id;
