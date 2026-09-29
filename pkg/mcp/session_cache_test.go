package mcp

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// stubSession records whether it was destroyed, and can be marked dead.
type stubSession struct {
	baseSession
	destroyed atomic.Bool
	dead      atomic.Bool
}

func (s *stubSession) start(context.Context) error { return nil }

func (s *stubSession) alive() bool { return !s.dead.Load() && !s.destroyed.Load() }

func (s *stubSession) getTools(context.Context) ([]*ToolDefinition, error) { return nil, nil }

func (s *stubSession) callTool(context.Context, *sdk.CallToolParams) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{}, nil
}

func (s *stubSession) destroy(context.Context) error {
	s.destroyed.Store(true)
	return nil
}

func (c *MemorySessionCache) expiryFor(t *testing.T, connectionID, convID string) time.Time {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.byConversationConnectionKey[conversationConnectionKey{connectionID, convID}]
	if !ok {
		t.Fatalf("no cache entry for %s/%s", connectionID, convID)
	}
	return entry.expiresAt
}

func TestSessionCacheMissReturnsNothing(t *testing.T) {
	cache := NewMemorySessionCache(time.Minute)
	defer cache.Close()

	session, err := cache.GetConversationSession(context.Background(), "conn", "conv")
	if err != nil {
		t.Fatalf("GetConversationSession: %v", err)
	}
	if session != nil {
		t.Errorf("expected no session, got %T", session)
	}
}

// The TTL is an idle timeout, not a lifetime cap: every lookup pushes it
// forward. A conversation that keeps using a connection keeps its session, which
// is the point — but it also means a session that has gone bad is never reaped
// while the conversation is still calling it.
func TestSessionCacheTTLSlidesOnEveryLookup(t *testing.T) {
	cache := NewMemorySessionCache(100 * time.Millisecond)
	defer cache.Close()

	ctx := context.Background()
	if err := cache.SetConversationSession(ctx, "conn", "conv", &stubSession{}); err != nil {
		t.Fatalf("SetConversationSession: %v", err)
	}

	before := cache.expiryFor(t, "conn", "conv")
	time.Sleep(40 * time.Millisecond)

	if _, err := cache.GetConversationSession(ctx, "conn", "conv"); err != nil {
		t.Fatalf("GetConversationSession: %v", err)
	}

	after := cache.expiryFor(t, "conn", "conv")
	if !after.After(before) {
		t.Fatal("expiry did not move forward, so the TTL is absolute rather than idle-based")
	}

	// Reading past several TTLs must keep the entry alive.
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		session, err := cache.GetConversationSession(ctx, "conn", "conv")
		if err != nil {
			t.Fatalf("GetConversationSession: %v", err)
		}
		if session == nil {
			t.Fatal("session was evicted while still being read")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Replacing a conversation's session has to release the one it displaces, or the
// subprocess or server-side session it holds leaks until the process exits.
func TestSessionCacheDestroysReplacedSession(t *testing.T) {
	cache := NewMemorySessionCache(time.Minute)
	defer cache.Close()

	ctx := context.Background()
	first := &stubSession{}
	second := &stubSession{}

	if err := cache.SetConversationSession(ctx, "conn", "conv", first); err != nil {
		t.Fatalf("SetConversationSession: %v", err)
	}
	if err := cache.SetConversationSession(ctx, "conn", "conv", second); err != nil {
		t.Fatalf("SetConversationSession: %v", err)
	}

	if !first.destroyed.Load() {
		t.Error("the displaced session was not destroyed")
	}
	if second.destroyed.Load() {
		t.Error("the replacement session should not have been destroyed")
	}

	current, err := cache.GetConversationSession(ctx, "conn", "conv")
	if err != nil {
		t.Fatalf("GetConversationSession: %v", err)
	}
	if current != second {
		t.Error("cache did not return the replacement session")
	}
}

// Storing the same session twice must not destroy it.
func TestSessionCacheIdempotentSet(t *testing.T) {
	cache := NewMemorySessionCache(time.Minute)
	defer cache.Close()

	ctx := context.Background()
	session := &stubSession{}

	for range 2 {
		if err := cache.SetConversationSession(ctx, "conn", "conv", session); err != nil {
			t.Fatalf("SetConversationSession: %v", err)
		}
	}
	if session.destroyed.Load() {
		t.Error("re-storing the same session destroyed it")
	}
}

// Sessions are scoped to one conversation and connection pair.
func TestSessionCacheKeysByConversationAndConnection(t *testing.T) {
	cache := NewMemorySessionCache(time.Minute)
	defer cache.Close()

	ctx := context.Background()
	a := &stubSession{}
	b := &stubSession{}

	if err := cache.SetConversationSession(ctx, "conn", "conv-1", a); err != nil {
		t.Fatal(err)
	}
	if err := cache.SetConversationSession(ctx, "conn", "conv-2", b); err != nil {
		t.Fatal(err)
	}

	got, err := cache.GetConversationSession(ctx, "conn", "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != a {
		t.Error("conv-1 got the wrong session")
	}
	if a.destroyed.Load() || b.destroyed.Load() {
		t.Error("distinct conversations must not displace each other")
	}

	other, err := cache.GetConversationSession(ctx, "other-conn", "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if other != nil {
		t.Error("a different connection must not share the session")
	}
}

// A session whose peer has gone must not be handed out. The sliding TTL measures
// idleness, so without this a conversation that keeps calling a dead session
// keeps its expiry fresh and never gets a replacement.
func TestSessionCacheEvictsDeadSessionOnLookup(t *testing.T) {
	cache := NewMemorySessionCache(time.Minute)
	defer cache.Close()

	ctx := context.Background()
	session := &stubSession{}
	if err := cache.SetConversationSession(ctx, "conn", "conv", session); err != nil {
		t.Fatalf("SetConversationSession: %v", err)
	}

	if got, _ := cache.GetConversationSession(ctx, "conn", "conv"); got != session {
		t.Fatal("expected the live session back")
	}

	session.dead.Store(true)

	got, err := cache.GetConversationSession(ctx, "conn", "conv")
	if err != nil {
		t.Fatalf("GetConversationSession: %v", err)
	}
	if got != nil {
		t.Error("a dead session was handed out")
	}
	if !session.destroyed.Load() {
		t.Error("the dead session was not released")
	}

	// The entry is gone, so the next lookup is a clean miss and the caller
	// establishes a replacement.
	cache.mu.Lock()
	_, stillCached := cache.byConversationConnectionKey[conversationConnectionKey{"conn", "conv"}]
	cache.mu.Unlock()
	if stillCached {
		t.Error("the dead entry was left in the cache")
	}
}
