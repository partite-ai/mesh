package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
)

func TestAgentToolsProviderFetchesConnectionsInParallel(t *testing.T) {
	const conns = 4
	const delay = 50 * time.Millisecond

	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	store := benchConnStore{}
	names := map[string]string{}
	selectors := make([]ConnectionToolSelector, 0, conns)
	for i := range conns {
		id := fmt.Sprintf("conn-%d", i)
		store[id] = &benchConnection{
			id: id,
			transport: &benchTransport{
				tools: []*ToolDefinition{{
					Name:        fmt.Sprintf("tool-%d", i),
					InputSchema: json.RawMessage(`{"type":"object"}`),
				}},
				delay: delay,
			},
		}
		names[id] = id
		selectors = append(selectors, ConnectionIDConnectionToolSelector(id))
	}

	gateway := NewGateway(store, pool, nil)
	provider := NewAgentToolsProvider(gateway, selectors, names)

	ac, err := provider.PrepareAllowedContext(context.Background(), benchConvo{}, "req-1", func(boundary.Provided) bool { return true })
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	defs, err := ac.ToolDefinitions(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed >= 3*delay {
		t.Fatalf("ToolDefinitions took %v across %d connections of %v delay; expected parallel fetch", elapsed, conns, delay)
	}
	if len(defs) != conns {
		t.Fatalf("got %d tools, want %d", len(defs), conns)
	}
	for i := range conns {
		want := fmt.Sprintf("tool-%d", i)
		if defs[i].Name != want {
			t.Errorf("defs[%d].Name = %q, want %q (connection order must be preserved)", i, defs[i].Name, want)
		}
	}
}

type failingTransport struct {
	err error
}

func (f failingTransport) start(context.Context) error                       { return nil }
func (f failingTransport) alive() bool                                 { return true }
func (f failingTransport) getTools(context.Context) ([]*ToolDefinition, error) { return nil, f.err }
func (f failingTransport) callTool(context.Context, *ToolCall) (*sdk.CallToolResult, error) {
	return nil, nil
}
func (f failingTransport) readResource(context.Context, string) (*sdk.ReadResourceResult, error) {
	return nil, nil
}
func (f failingTransport) close(context.Context) error { return nil }

type blockingTransport struct {
	cancelled atomic.Bool
}

func (b *blockingTransport) start(context.Context) error { return nil }
func (b *blockingTransport) alive() bool                 { return true }
func (b *blockingTransport) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	<-ctx.Done()
	b.cancelled.Store(true)
	return nil, ctx.Err()
}
func (b *blockingTransport) callTool(context.Context, *ToolCall) (*sdk.CallToolResult, error) {
	return nil, nil
}
func (b *blockingTransport) readResource(context.Context, string) (*sdk.ReadResourceResult, error) {
	return nil, nil
}
func (b *blockingTransport) close(context.Context) error { return nil }

func TestAgentToolsProviderFastFailsAndCancelsSiblings(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	wantErr := errors.New("unauthorized")
	blocker := &blockingTransport{}
	store := benchConnStore{
		"slow": &benchConnection{id: "slow", transport: blocker},
		"fail": &benchConnection{id: "fail", transport: failingTransport{err: wantErr}},
	}
	names := map[string]string{"slow": "slow", "fail": "fail"}
	selectors := []ConnectionToolSelector{
		ConnectionIDConnectionToolSelector("slow"),
		ConnectionIDConnectionToolSelector("fail"),
	}

	gateway := NewGateway(store, pool, nil)
	provider := NewAgentToolsProvider(gateway, selectors, names)
	ac, err := provider.PrepareAllowedContext(context.Background(), benchConvo{}, "req-1", func(boundary.Provided) bool { return true })
	if err != nil {
		t.Fatal(err)
	}

	_, err = ac.ToolDefinitions(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	deadline := time.Now().Add(time.Second)
	for !blocker.cancelled.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !blocker.cancelled.Load() {
		t.Fatal("sibling transport fetch was not cancelled after failure")
	}
}

func TestNewNotedMessageTypePrecomputesAndIsolates(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{
		"type": "object",
		"properties": {
			"image": {"type": "string", "description": "The picture."},
			"caption": {"type": "string"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	noted := newNotedMessageType(schema, map[string][]string{"image": {"image/png"}})
	if !noted.hasNoted {
		t.Fatal("expected noted properties to be precomputed")
	}

	first := noted.EncodeJSONSchema()
	first["description"] = "mutated"
	second := noted.EncodeJSONSchema()
	if _, ok := second["description"]; ok {
		t.Fatal("mutating one EncodeJSONSchema result leaked to the next")
	}

	encoded, err := json.Marshal(second["properties"])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"image":{"type":"string","description":"The picture. Takes the handle of a resource of type image/png."},"caption":{"type":"string"}}`
	if string(encoded) != want {
		t.Errorf("properties = %s, want %s", encoded, want)
	}
}
