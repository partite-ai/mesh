package main

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/mcp"
)

var mcpExecutor = mcp.NewLocalStdioExecutor()

type mcpConnectionStore struct {
	mcpServers map[string]any
}

func (s *mcpConnectionStore) GetConnection(ctx context.Context, id string) (mcp.Connection, error) {
	if conn, ok := s.mcpServers[id]; ok {
		switch conn := conn.(type) {
		case *HttpMcpServer:
			return mcp.NewStdioConnection(id, mcpExecutor, "npx", []string{
				"mcp-remote",
				conn.URL,
			}, nil), nil
		case *StdioMcpServer:
			return mcp.NewStdioConnection(id, mcpExecutor, conn.Command, conn.Args, nil), nil
		default:
			return nil, fmt.Errorf("unknown connection type for ID: %s", id)
		}
	}
	return nil, fmt.Errorf("connection not found: %s", id)
}
