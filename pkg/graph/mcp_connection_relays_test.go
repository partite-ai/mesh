package graph

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
)

// tunnelStore hands back a tunnel connection over a fixed set of relays.
type tunnelStore struct {
	attached []*mcp.RelaySession
}

func (s *tunnelStore) GetConnection(context.Context, string) (mcp.Connection, error) {
	return mcp.NewTunnelConnection("conn-1", nil, &fixedSessionStore{attached: s.attached}, nil), nil
}

// fixedSessionStore reports a fixed set of live relays. Only that read is
// exercised here.
type fixedSessionStore struct {
	attached []*mcp.RelaySession
}

func (s *fixedSessionStore) LiveSessions(context.Context, string, string) ([]*mcp.RelaySession, error) {
	return s.attached, nil
}

func (s *fixedSessionStore) Declaration(context.Context, string, string) (*mcp.RelaySession, error) {
	return nil, nil
}

func (s *fixedSessionStore) PeekDeclaration(context.Context, string, string) (*mcp.RelaySession, error) {
	return nil, nil
}

func (s *fixedSessionStore) CreateSession(context.Context, *mcp.TunnelKey, *mcp.RelaySession, string) (string, error) {
	return "", mcp.ErrRelaySessionGone
}

func (s *fixedSessionStore) ResolveSession(context.Context, string, string) (*mcp.RelaySession, error) {
	return nil, mcp.ErrRelaySessionGone
}

func (s *fixedSessionStore) TouchSession(context.Context, string) error { return nil }
func (s *fixedSessionStore) EndSession(context.Context, string) error   { return nil }

func subscriptionModelFor(t *testing.T) *model.McpConnectionSubscription {
	t.Helper()
	return &model.McpConnectionSubscription{
		ID:           common.EntityID[configuration.McpConnectionSubscription](7),
		ConnectionID: common.EntityID[configuration.McpConnection](42),
		Name:         "dev",
	}
}

// What an operator needs to see about a relay is what mesh recorded when it
// attached.
func TestSubscriptionReportsItsRelays(t *testing.T) {
	keyID := common.EntityID[configuration.McpConnectionTunnelKey](9).ExternalRepresentation()
	attachedAt := time.Now().Add(-time.Hour)

	store := &tunnelStore{attached: []*mcp.RelaySession{{
		Tools:          []*mcp.ToolDefinition{{Name: "restart", Description: "restarts it"}},
		CreatedAt:      attachedAt,
		RemoteAddr:     "10.0.0.1:5000",
		ForwardedFor:   "203.0.113.7",
		TunnelKeyID:    keyID,
		TunnelKeyLabel: "laptop-bob",
		ClientName:     "partite-mcp-relay",
		ClientVersion:  "0.1.0",
	}}}

	resolver := &mcpConnectionSubscriptionResolver{&Resolver{mcpConnectionStore: store}}
	relays, err := resolver.Relays(context.Background(), subscriptionModelFor(t))
	if err != nil {
		t.Fatalf("Relays: %v", err)
	}
	if len(relays) != 1 {
		t.Fatalf("want one relay, got %d", len(relays))
	}

	relay := relays[0]
	if relay.RemoteAddress != "10.0.0.1:5000" {
		t.Errorf("remote address: %q", relay.RemoteAddress)
	}
	if relay.ForwardedFor == nil || *relay.ForwardedFor != "203.0.113.7" {
		t.Errorf("forwarded address: %v", relay.ForwardedFor)
	}
	if relay.TunnelKeyID.ExternalRepresentation() != keyID {
		t.Errorf("tunnel key: %q, want %q", relay.TunnelKeyID.ExternalRepresentation(), keyID)
	}
	if relay.TunnelKeyLabel != "laptop-bob" {
		t.Errorf("tunnel key label: %q", relay.TunnelKeyLabel)
	}
	if relay.ClientName == nil || *relay.ClientName != "partite-mcp-relay" {
		t.Errorf("client name: %v", relay.ClientName)
	}
	if relay.ClientVersion == nil || *relay.ClientVersion != "0.1.0" {
		t.Errorf("client version: %v", relay.ClientVersion)
	}
	if !relay.AttachedAt.Equal(attachedAt) {
		t.Errorf("attached at: %v", relay.AttachedAt)
	}
	if len(relay.Tools) != 1 || relay.Tools[0].Name != "restart" {
		t.Errorf("the relay's declared tools are missing: %+v", relay.Tools)
	}
}

// A proxy that reported nothing leaves the field null rather than empty, so a
// reader is not shown a blank address as if it were one.
func TestRelayWithoutAForwardedAddressReportsNull(t *testing.T) {
	store := &tunnelStore{attached: []*mcp.RelaySession{{
		RemoteAddr:  "10.0.0.1:5000",
		TunnelKeyID: common.EntityID[configuration.McpConnectionTunnelKey](9).ExternalRepresentation(),
	}}}

	resolver := &mcpConnectionSubscriptionResolver{&Resolver{mcpConnectionStore: store}}
	relays, err := resolver.Relays(context.Background(), subscriptionModelFor(t))
	if err != nil {
		t.Fatalf("Relays: %v", err)
	}
	if relays[0].ForwardedFor != nil {
		t.Errorf("want null, got %q", *relays[0].ForwardedFor)
	}
}

// Nothing attached is an ordinary answer, not a failure.
func TestSubscriptionWithNoRelaysReportsNone(t *testing.T) {
	resolver := &mcpConnectionSubscriptionResolver{&Resolver{mcpConnectionStore: &tunnelStore{}}}
	relays, err := resolver.Relays(context.Background(), subscriptionModelFor(t))
	if err != nil {
		t.Fatalf("Relays: %v", err)
	}
	if len(relays) != 0 {
		t.Fatalf("want none, got %d", len(relays))
	}
}

// A connection that is no longer a tunnel has no relays, and asking is not an
// error: its subscriptions may still be stored.
func TestRelaysOnANonTunnelConnectionAreEmpty(t *testing.T) {
	resolver := &mcpConnectionSubscriptionResolver{&Resolver{mcpConnectionStore: &recordingConnectionStore{}}}
	relays, err := resolver.Relays(context.Background(), subscriptionModelFor(t))
	if err != nil {
		t.Fatalf("Relays: %v", err)
	}
	if len(relays) != 0 {
		t.Fatalf("want none, got %d", len(relays))
	}
}
