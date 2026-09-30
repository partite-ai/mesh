-- +goose Up

-- "Server initiated HTTP" described the mechanism from the wrong end. The
-- mechanism is a tunnel, and the process that speaks it is a relay.
UPDATE mcp_connection SET transport = 'tunnel' WHERE transport = 'server_initiated_http';

-- +goose Down
UPDATE mcp_connection SET transport = 'server_initiated_http' WHERE transport = 'tunnel';
