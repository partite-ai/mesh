package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func prepareExplore(t *testing.T, gateway *Gateway, target ExploreTarget) *PreparedExplore {
	t.Helper()
	prepared, err := gateway.PrepareExplore(context.Background(), target)
	if err != nil {
		t.Fatalf("PrepareExplore: %v", err)
	}
	return prepared
}

// Browsing a connection must not disturb anything using it, so the session it
// opens is its own and is closed again.
func TestInspectToolsOpensAndClosesItsOwnSession(t *testing.T) {
	// A server that mints a session id is the case where teardown is observable:
	// that is the only one the transport sends DELETE for.
	server := &fakeMCPServer{mintSessionID: "sess-1", negotiatedVersion: "2025-11-25"}
	connection, _ := newTestConnection(t, server)

	gateway := &Gateway{}
	tools, err := gateway.InspectTools(context.Background(), prepareExplore(t, gateway, ExploreTarget{Connection: connection}))
	if err != nil {
		t.Fatalf("InspectTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("got %+v", tools)
	}
	// The richer fields the explorer renders have to survive the conversion.
	if tools[0].Title != "Echo" || tools[0].Description != "echoes" {
		t.Errorf("the tool's description did not survive: %+v", tools[0])
	}

	// Teardown is deliberately off the request's context, so it is observed rather
	// than assumed.
	deadline := time.Now().Add(2 * time.Second)
	for {
		server.mu.Lock()
		deleted := server.deleted
		server.mu.Unlock()
		if deleted {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the session was never torn down")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// What the server answered reaches the caller as it was sent.
func TestInvokeToolReturnsWhatTheServerAnswered(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	connection, _ := newTestConnection(t, server)

	gateway := &Gateway{}
	result, err := gateway.InvokeTool(context.Background(),
		prepareExplore(t, gateway, ExploreTarget{Connection: connection}), "echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatalf("InvokeTool: %v", err)
	}
	if result.IsError {
		t.Fatalf("the call was reported as failed: %+v", result)
	}
	if len(result.Content) != 1 {
		t.Fatalf("want one content block, got %d", len(result.Content))
	}

	if _, ok := server.requestFor("tools/call"); !ok {
		t.Error("the server was never asked to call the tool")
	}
}

// A tunnel's tools come from what its relays declared, and which relays those are
// is decided by the tags standing in for a conversation's.
func TestInspectToolsOnATunnelFollowsTheTags(t *testing.T) {
	sessions := &fakeSessionStore{bySubID: map[string]*RelaySession{
		"sub-dev":  {Tools: []*ToolDefinition{{Name: "restart"}}},
		"sub-prod": {Tools: []*ToolDefinition{{Name: "read"}}},
	}}
	subscriptions := &fakeSubscriptionStore{subscriptions: []*Subscription{
		{ID: "sub-dev", Name: "dev", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		{ID: "sub-prod", Name: "prod", Criteria: []Tag{{Name: "env", Value: "prod"}}},
	}}
	connection := NewTunnelConnection("conn-1", queueStoreAdapter{endpointQueueStore: newEndpointQueueStore()}, sessions, subscriptions)

	gateway := &Gateway{}
	tools, err := gateway.InspectTools(context.Background(), prepareExplore(t, gateway, ExploreTarget{
		Connection: connection,
		Tags:       []Tag{{Name: "env", Value: "dev"}},
	}))
	if err != nil {
		t.Fatalf("InspectTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "restart" {
		t.Fatalf("the dev subscription's tools were not used: %+v", tools)
	}

	// No tags matches neither subscription, and saying so beats quietly answering
	// with one of them.
	_, err = gateway.InspectTools(context.Background(), prepareExplore(t, gateway, ExploreTarget{Connection: connection}))
	if err == nil {
		t.Fatal("expected untagged exploration of a routing connection to be refused")
	}
}

// A tunnel with nothing declared asks the relays, which is a wait rather than an
// answer. An interactive caller has to be able to stop waiting.
func TestInspectToolsOnATunnelRespectsTheDeadline(t *testing.T) {
	sessions := &fakeSessionStore{bySubID: map[string]*RelaySession{}}
	subscriptions := &fakeSubscriptionStore{subscriptions: []*Subscription{{ID: "sub-1", Name: "dev"}}}
	connection := NewTunnelConnection("conn-1",
		queueStoreAdapter{endpointQueueStore: newEndpointQueueStore()}, sessions, subscriptions)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	gateway := &Gateway{}
	started := time.Now()
	if _, err := gateway.InspectTools(ctx, prepareExplore(t, gateway, ExploreTarget{Connection: connection})); err == nil {
		t.Fatal("expected the wait for a relay to end with the deadline")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("the deadline was not respected: waited %v", elapsed)
	}
}
