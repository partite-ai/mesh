package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

var benchToolSchema = json.RawMessage(`{
	"type": "object",
	"properties": {
		"repository": {"type": "string", "description": "owner/repo"},
		"query": {"type": "string", "description": "Search query"},
		"state": {"type": "string", "enum": ["open", "closed", "all"]},
		"labels": {"type": "array", "items": {"type": "string"}},
		"filters": {
			"type": "object",
			"properties": {
				"author": {"type": "string"},
				"assignee": {"type": "string"},
				"limit": {"type": "integer", "minimum": 1, "maximum": 100}
			}
		}
	},
	"required": ["repository", "query"]
}`)

func BenchmarkToolDefinitionHash(b *testing.B) {
	td := &ToolDefinition{
		Name:        "search_issues",
		InputSchema: benchToolSchema,
	}
	b.ReportAllocs()
	for b.Loop() {
		if h := td.Hash(); h == "" {
			b.Fatal("empty hash")
		}
	}
}

type benchConvo struct {
	conversation.Conversation
}

func (benchConvo) ID() string                                                   { return "conv-bench" }
func (benchConvo) Tags() []*conversation.Tag                                      { return nil }
func (benchConvo) ResourceArgumentMediaTypes(context.Context) ([]string, error) { return nil, nil }

type benchTransport struct {
	toolCache
	tools []*ToolDefinition
	delay time.Duration
	calls atomic.Int64
}

func (t *benchTransport) start(context.Context) error { return nil }
func (t *benchTransport) alive() bool                 { return true }
func (t *benchTransport) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return t.getToolsVia(ctx, func(ctx context.Context) ([]*ToolDefinition, error) {
		t.calls.Add(1)
		if t.delay > 0 {
			select {
			case <-time.After(t.delay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return t.tools, nil
	})
}
func (t *benchTransport) callTool(context.Context, *ToolCall) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{}, nil
}
func (t *benchTransport) readResource(context.Context, string) (*sdk.ReadResourceResult, error) {
	return &sdk.ReadResourceResult{}, nil
}
func (t *benchTransport) close(context.Context) error { return nil }

type benchConnection struct {
	id        string
	transport ConnectionTransport
}

func (c *benchConnection) ID() string      { return c.id }
func (c *benchConnection) poolKey() string { return c.id }
func (c *benchConnection) newTransport(context.Context, *transportRequest) (ConnectionTransport, error) {
	return c.transport, nil
}

type benchConnStore map[string]Connection

func (s benchConnStore) GetConnection(_ context.Context, id string) (Connection, error) {
	c, ok := s[id]
	if !ok {
		return nil, fmt.Errorf("unknown connection %s", id)
	}
	return c, nil
}

func makeBenchTools(prefix string, count int) []*ToolDefinition {
	tools := make([]*ToolDefinition, count)
	for i := range count {
		tools[i] = &ToolDefinition{
			Name:        fmt.Sprintf("%s_tool_%02d", prefix, i),
			Description: "Benchmark tool definition",
			InputSchema: json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"id":{"type":"string","description":"tool %s_%02d"},"limit":{"type":"integer","minimum":1,"maximum":100},"filter":{"type":"object","properties":{"state":{"type":"string","enum":["open","closed"]}}}},"required":["id"]}`, prefix, i)),
		}
	}
	return tools
}

// BenchmarkAgentToolsProviderWarmSteps measures repeated per-step ToolDefinitions
// across 3 MCP connections (20 tools each = 60 tools) when tool lists are cached.
func BenchmarkAgentToolsProviderWarmSteps(b *testing.B) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	store := benchConnStore{}
	names := map[string]string{}
	selectors := make([]ConnectionToolSelector, 0, 3)
	for i := range 3 {
		id := fmt.Sprintf("conn-%d", i)
		store[id] = &benchConnection{
			id:        id,
			transport: &benchTransport{tools: makeBenchTools(id, 20)},
		}
		names[id] = id
		selectors = append(selectors, ConnectionIDConnectionToolSelector(id))
	}

	gateway := NewGateway(store, pool, nil)
	provider := NewAgentToolsProvider(gateway, selectors, names)
	ctx := context.Background()
	convo := benchConvo{}
	allowAll := func(boundary.Provided) bool { return true }

	ac, err := provider.PrepareAllowedContext(ctx, convo, "req-1", allowAll)
	if err != nil {
		b.Fatal(err)
	}
	// Warm the transport pool and tool cache.
	if _, err := ac.ToolDefinitions(ctx); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		defs, err := ac.ToolDefinitions(ctx)
		if err != nil {
			b.Fatal(err)
		}
		if len(defs) != 60 {
			b.Fatalf("got %d tools, want 60", len(defs))
		}
	}
}

// BenchmarkAgentToolsProviderColdMultiConn measures discovering tools across
// 4 MCP connections when each server has a 20ms tools/list round-trip.
func BenchmarkAgentToolsProviderColdMultiConn(b *testing.B) {
	ctx := context.Background()
	convo := benchConvo{}
	allowAll := func(boundary.Provided) bool { return true }

	b.ReportAllocs()
	for b.Loop() {
		pool := NewConnectionPool(time.Minute)
		store := benchConnStore{}
		names := map[string]string{}
		selectors := make([]ConnectionToolSelector, 0, 4)
		for i := range 4 {
			id := fmt.Sprintf("conn-%d", i)
			store[id] = &benchConnection{
				id:        id,
				transport: &benchTransport{tools: makeBenchTools(id, 10), delay: 20 * time.Millisecond},
			}
			names[id] = id
			selectors = append(selectors, ConnectionIDConnectionToolSelector(id))
		}
		gateway := NewGateway(store, pool, nil)
		provider := NewAgentToolsProvider(gateway, selectors, names)
		ac, err := provider.PrepareAllowedContext(ctx, convo, "req-1", allowAll)
		if err != nil {
			b.Fatal(err)
		}
		defs, err := ac.ToolDefinitions(ctx)
		if err != nil {
			b.Fatal(err)
		}
		if len(defs) != 40 {
			b.Fatalf("got %d tools, want 40", len(defs))
		}
		pool.Close()
	}
}
