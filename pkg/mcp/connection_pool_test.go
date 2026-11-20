package mcp

import (
	"context"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// stubSession records whether it was destroyed, and can be marked dead.
type stubSession struct {
	toolCache
	destroyed atomic.Bool
	dead      atomic.Bool
}

func (s *stubSession) start(context.Context) error { return nil }

func (s *stubSession) alive() bool { return !s.dead.Load() && !s.destroyed.Load() }

func (s *stubSession) getTools(context.Context) ([]*ToolDefinition, error) { return nil, nil }

func (s *stubSession) callTool(context.Context, *ToolCall) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{}, nil
}

func (s *stubSession) readResource(context.Context, string) (*sdk.ReadResourceResult, error) {
	return &sdk.ReadResourceResult{}, nil
}

func (s *stubSession) close(context.Context) error {
	s.destroyed.Store(true)
	return nil
}

// stubConnection hands out stub sessions and can say whether it is poolable.
type stubConnection struct {
	key      string
	sessions []*stubSession
}

func (c *stubConnection) ID() string { return "conn-1" }

func (c *stubConnection) newTransport(context.Context, *transportRequest) (ConnectionTransport, error) {
	session := &stubSession{}
	c.sessions = append(c.sessions, session)
	return session, nil
}

func (c *stubConnection) poolKey() string { return c.key }

var _ PoolableConnection = (*stubConnection)(nil)

// A poolable connection reuses one transport, because a transport belongs to the
// connection rather than to whoever is calling over it.
func TestPoolReusesOneSessionPerConnection(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	connection := &stubConnection{key: "conn-1"}
	ctx := context.Background()

	first, release, err := pool.transport(ctx, connection, &transportRequest{conversationID: "convo-a"})
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	release()

	// A different conversation, which the pool knows nothing about.
	second, release, err := pool.transport(ctx, connection, &transportRequest{conversationID: "convo-b"})
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	release()

	if first != second {
		t.Fatal("a poolable connection should reuse its transport")
	}
	if len(connection.sessions) != 1 {
		t.Fatalf("expected one session to be opened, got %d", len(connection.sessions))
	}
	if connection.sessions[0].destroyed.Load() {
		t.Fatal("releasing a pooled session must not destroy it")
	}
}

// A connection assembled for one operation carries credentials that are not the
// stored ones, so its transport is never shared and is released when done.
func TestPoolDoesNotShareUnpoolableConnections(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	connection := &stubConnection{}
	ctx := context.Background()

	first, releaseFirst, err := pool.transport(ctx, connection, nil)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	second, releaseSecond, err := pool.transport(ctx, connection, nil)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if first == second {
		t.Fatal("an unpoolable connection must not share a transport")
	}

	releaseFirst()
	releaseSecond()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if connection.sessions[0].destroyed.Load() && connection.sessions[1].destroyed.Load() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("releasing an unpoolable session should destroy it")
}

// Nothing revives a transport whose peer dropped it, so the pool replaces it
// rather than handing it out again.
func TestPoolReplacesADeadSession(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()

	connection := &stubConnection{key: "conn-1"}
	ctx := context.Background()

	first, release, err := pool.transport(ctx, connection, nil)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	release()
	first.(*stubSession).dead.Store(true)

	second, release, err := pool.transport(ctx, connection, nil)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	release()

	if first == second {
		t.Fatal("a dead transport was handed out")
	}
	if !first.(*stubSession).destroyed.Load() {
		t.Fatal("the dead transport was not released")
	}
}

// Closing the pool releases what it holds, so a shutdown does not leave
// transports open.
func TestPoolCloseReleasesSessions(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	connection := &stubConnection{key: "conn-1"}

	_, release, err := pool.transport(context.Background(), connection, nil)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	release()

	pool.Close()
	if !connection.sessions[0].destroyed.Load() {
		t.Fatal("closing the pool should release its transports")
	}
}

// A stored connection whose credentials changed gets a transport of its own,
// so one opened with the old credentials is not handed out again.
func TestPoolKeyChangesWithTheCredentials(t *testing.T) {
	endpoint, _ := url.Parse("https://mcp.example/mcp")
	stored := func(password string) string {
		return NewStreamableHTTPConnection(StreamableHTTPConfig{
			ID:       "mcpc_1",
			Endpoint: endpoint,
			AuthFlow: AuthFlowBasic,
			Username: "ada",
			Password: password,
			Poolable: true,
		}).poolKey()
	}
	if stored("one") == stored("two") {
		t.Error("a new password kept the pool key")
	}
	if stored("one") != stored("one") {
		t.Error("the same settings gave different pool keys")
	}
}

// racingConnection holds its first open until release is closed, so a second
// caller opens and pools a transport while the first is still opening.
type racingConnection struct {
	stubConnection
	mu      sync.Mutex
	opens   int
	entered chan struct{}
	release chan struct{}
}

func (c *racingConnection) newTransport(ctx context.Context, req *transportRequest) (ConnectionTransport, error) {
	c.mu.Lock()
	c.opens++
	first := c.opens == 1
	c.mu.Unlock()
	if first {
		close(c.entered)
		<-c.release
	}
	return &stubSession{}, nil
}

// Two callers that open the same cold connection at once both get the one
// transport the pool keeps, and it is open.
func TestPoolCallersThatOpenAtOnceShareTheKeptTransport(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	defer pool.Close()
	connection := &racingConnection{stubConnection: stubConnection{key: "conn-1"}, entered: make(chan struct{}), release: make(chan struct{})}
	ctx := context.Background()

	firstDone := make(chan ConnectionTransport, 1)
	go func() {
		transport, release, err := pool.transport(ctx, connection, &transportRequest{})
		if err != nil {
			t.Errorf("first: %v", err)
		}
		release()
		firstDone <- transport
	}()
	<-connection.entered

	second, release, err := pool.transport(ctx, connection, &transportRequest{})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	release()
	close(connection.release)
	first := <-firstDone

	if first != second {
		t.Error("the callers got different transports, want the one the pool kept")
	}
	if !first.alive() || !second.alive() {
		t.Error("a caller got a closed transport")
	}
}

// A transport opened after the pool closed is the caller's own, open until it
// is released.
func TestPoolThatClosedHandsOutTransportsOpenUntilReleased(t *testing.T) {
	pool := NewConnectionPool(time.Minute)
	pool.Close()
	connection := &stubConnection{key: "conn-1"}

	transport, release, err := pool.transport(context.Background(), connection, &transportRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !transport.alive() {
		t.Fatal("the transport is closed before it was used")
	}
	release()
	if transport.alive() {
		t.Error("the transport is open after it was released")
	}
}

// A transport a call still holds stays open however long the call runs, and
// is closed once it has been released and left idle for the timeout.
func TestPoolKeepsATransportOpenWhileACallHoldsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pool := NewConnectionPool(time.Minute)
		defer pool.Close()
		connection := &stubConnection{key: "conn-1"}

		_, release, err := pool.transport(t.Context(), connection, &transportRequest{conversationID: "convo-a"})
		if err != nil {
			t.Fatal(err)
		}
		session := connection.sessions[0]

		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if session.destroyed.Load() {
			t.Fatal("the reaper closed a transport that a call still holds")
		}

		release()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if !session.destroyed.Load() {
			t.Error("the reaper left a released transport open past the idle timeout")
		}
	})
}
