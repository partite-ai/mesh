package configuration

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

func (q *McpConnectionQueries) CreateMcpConnection(ctx context.Context, params *McpConnectionCreateParams) (*McpConnection, error) {
	transportName, err := q.getTransportName(params.Transport)
	if err != nil {
		return nil, fmt.Errorf("failed to get transport name: %w", err)
	}

	createR, err := q.createMcpConnection(ctx, params.Name, transportName)
	if err != nil {
		return nil, fmt.Errorf("failed to create MCP connection: %w", err)
	}

	if err := q.storeTransport(ctx, createR.ID, params.Transport); err != nil {
		return nil, fmt.Errorf("failed to store transport settings: %w", err)
	}

	return &McpConnection{
		ID:        createR.ID,
		Name:      params.Name,
		Transport: params.Transport,
		CreatedAt: createR.CreatedAt,
		UpdatedAt: createR.UpdatedAt,
	}, nil
}

func (q *McpConnectionQueries) UpdateMcpConnection(ctx context.Context, id McpConnectionID, params *McpConnectionUpdateParams) (*McpConnection, error) {
	var updateTransportName optional.Optional[string]
	if params.Transport.IsSet() {
		transportName, err := q.getTransportName(params.Transport.Value())
		if err != nil {
			return nil, fmt.Errorf("failed to get transport name: %w", err)
		}
		updateTransportName = optional.Of(transportName)
	}

	err := q.updateMcpConnection(ctx, id, params.Name, updateTransportName)
	if err != nil {
		return nil, fmt.Errorf("failed to update MCP connection: %w", err)
	}

	if params.Transport.IsSet() {
		err = q.storeTransport(ctx, id, params.Transport.Value())
		if err != nil {
			return nil, fmt.Errorf("failed to store transport settings: %w", err)
		}
	}

	return q.GetMcpConnectionByID(ctx, id)
}

func (q *McpConnectionQueries) GetMcpConnectionByID(ctx context.Context, id McpConnectionID) (*McpConnection, error) {
	state, err := q.getMcpConnectionByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get MCP connection by ID: %w", err)
	}

	conn := mcpConnectionStateToMcpConnection(state)
	return conn, nil
}

func (q *McpConnectionQueries) FindAllMcpConnections(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[McpConnection, string], error) {
	rows, err := q.findAllMcpConnections(ctx, page)
	if err != nil {
		return common.PagedRowSet[McpConnection, string]{}, fmt.Errorf("failed to find all MCP connections: %w", err)
	}

	connections := make(common.PagedRowSet[McpConnection, string], 0, len(rows))
	for i := range rows {
		conn := mcpConnectionStateToMcpConnection(&rows[i].Row)
		if conn != nil {
			connections = append(connections, &common.PagedRow[McpConnection, string]{
				Row:    *conn,
				Cursor: rows[i].Cursor,
				IsLast: rows[i].IsLast,
			})
		}
	}

	return connections, nil
}

func (q *McpConnectionQueries) getTransportName(transport McpConnectionTransport) (string, error) {
	switch transport.(type) {
	case *McpConnectionTransportHTTP:
		return "http", nil
	case *McpConnectionTransportServerInitiatedHTTP:
		return "server_initiated_http", nil
	case *McpConnectionTransportStdio:
		return "stdio", nil
	default:
		return "", fmt.Errorf("invalid transport type: %T", transport)
	}
}

func mcpConnectionStateToMcpConnection(state *mcpConnectionDBState) *McpConnection {
	connection := &McpConnection{
		ID:        state.ID,
		Name:      state.Name,
		CreatedAt: state.CreatedAt,
		UpdatedAt: state.UpdatedAt,
	}

	switch state.Transport {
	case "http":
		connection.Transport = &McpConnectionTransportHTTP{
			URL:                state.HttpUrl.Value(),
			AuthenticationType: state.HttpAuthenticationType.Value(),
			Headers:            state.HttpHeaders,
		}
	case "server_initiated_http":
		connection.Transport = &McpConnectionTransportServerInitiatedHTTP{}
	case "stdio":
		connection.Transport = &McpConnectionTransportStdio{
			Command:     state.StdioCommand.Value(),
			Arguments:   state.StdioArguments,
			Environment: state.StdioEnvironment,
		}
	default:
		return nil
	}

	return connection
}

func (q *McpConnectionQueries) storeTransport(ctx context.Context, connectionID McpConnectionID, transport McpConnectionTransport) error {
	switch ct := transport.(type) {
	case *McpConnectionTransportHTTP:

		err := q.createMcpConnectionHttpSettings(ctx, connectionID, ct)
		if err != nil {
			return fmt.Errorf("failed to create HTTP settings: %w", err)
		}
	case *McpConnectionTransportServerInitiatedHTTP:
	case *McpConnectionTransportStdio:
		err := q.createMcpConnectionStdioSettings(ctx, connectionID, ct)
		if err != nil {
			return fmt.Errorf("failed to create stdio settings: %w", err)
		}
	default:
		return fmt.Errorf("invalid transport type: %T", transport)
	}

	return nil
}
