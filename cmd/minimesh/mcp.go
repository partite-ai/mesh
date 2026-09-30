package main

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/mcp"
)

type mcpConnectionStore struct {
	mcpServers map[string]any
}

func (s *mcpConnectionStore) GetConnection(_ context.Context, id string) (mcp.Connection, error) {
	conn, ok := s.mcpServers[id]
	if !ok {
		return nil, fmt.Errorf("connection not found: %s", id)
	}

	switch conn := conn.(type) {
	case *HttpMcpServer:
		endpoint, err := url.Parse(conn.URL)
		if err != nil {
			return nil, fmt.Errorf("mcp server %s has an unreadable url: %w", id, err)
		}
		return mcp.NewStreamableHTTPConnection(mcp.StreamableHTTPConfig{
			ID:       id,
			Endpoint: endpoint,
		}), nil
	default:
		return nil, fmt.Errorf("unknown connection type for ID: %s", id)
	}
}
