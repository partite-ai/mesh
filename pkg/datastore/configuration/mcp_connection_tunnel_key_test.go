package configuration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/optional"
)

func tunnelConnection(t *testing.T, txDB *tx.DB) configuration.McpConnectionID {
	t.Helper()
	ctx := context.Background()

	created, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnection, error) {
		connections := configuration.NewMcpConnectionQueries(txDB)
		return connections.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name:      "tunnel",
			Transport: &configuration.McpConnectionTransportTunnel{},
		})
	})
	if err != nil {
		t.Fatalf("CreateMcpConnection: %v", err)
	}
	return created.ID
}

func subscription(t *testing.T, txDB *tx.DB, connectionID configuration.McpConnectionID, name string, criteria ...configuration.McpConnectionSubscriptionCriterion) *configuration.McpConnectionSubscription {
	t.Helper()
	ctx := context.Background()

	created, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnectionSubscription, error) {
		subs := configuration.NewMcpConnectionSubscriptionQueries(txDB)
		return subs.CreateMcpConnectionSubscription(ctx,
			&configuration.McpConnectionSubscriptionCreateParams{
				ConnectionID: connectionID,
				Name:         name,
				Criteria:     criteria,
			})
	})
	if err != nil {
		t.Fatalf("CreateMcpConnectionSubscription: %v", err)
	}
	return created
}

// A key minted before any subscription exists authenticates nothing. This is the
// property that makes it safe to show the secret when it is asked for.
func TestUnattachedTunnelKeyAuthenticatesNothing(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	store := confruntime.NewMcpTunnelStore(txDB)

	credential, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
		_, credential, err := store.CreateTunnelKey(ctx,
			optional.Optional[configuration.McpConnectionSubscriptionID]{}, "laptop-bob",
			optional.Optional[time.Time]{})
		return credential, err
	})
	if err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	kid, secret, _, err := mcp.ParseTunnelKey(credential)
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}

	if _, err := store.ResolveTunnelKey(ctx, kid, secret); !errors.Is(err, mcp.ErrTunnelKeyInvalid) {
		t.Fatalf("an unattached key must not resolve, got %v", err)
	}
}

// Attaching is what makes a key work, and it keeps working afterwards.
func TestAttachingATunnelKeyMakesItWork(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	store := confruntime.NewMcpTunnelStore(txDB)

	connectionID := tunnelConnection(t, txDB)
	sub := subscription(t, txDB, connectionID, "dev")

	credential, keyID, err := func() (string, configuration.McpConnectionTunnelKeyID, error) {
		var keyID configuration.McpConnectionTunnelKeyID
		credential, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
			key, credential, err := store.CreateTunnelKey(ctx,
				optional.Optional[configuration.McpConnectionSubscriptionID]{}, "laptop-bob",
				optional.Optional[time.Time]{})
			if err != nil {
				return "", err
			}
			keyID = key.ID
			return credential, nil
		})
		return credential, keyID, err
	}()
	if err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, store.AttachTunnelKeys(ctx, sub.ID, []configuration.McpConnectionTunnelKeyID{keyID})
	}); err != nil {
		t.Fatalf("AttachTunnelKeys: %v", err)
	}

	kid, secret, _, err := mcp.ParseTunnelKey(credential)
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}

	resolved, err := store.ResolveTunnelKey(ctx, kid, secret)
	if err != nil {
		t.Fatalf("ResolveTunnelKey after attaching: %v", err)
	}
	if resolved.SubscriptionID != sub.ID.ExternalRepresentation() {
		t.Fatalf("resolved to subscription %q, want %q", resolved.SubscriptionID, sub.ID.ExternalRepresentation())
	}
	// The connection comes from the subscription rather than being copied onto the
	// key, so the two can never disagree.
	if resolved.ConnectionID != connectionID.ExternalRepresentation() {
		t.Fatalf("resolved to connection %q, want %q", resolved.ConnectionID, connectionID.ExternalRepresentation())
	}
	if resolved.Label != "laptop-bob" {
		t.Fatalf("resolved label %q", resolved.Label)
	}
}

// A key belongs to one subscription. Attaching cannot move it, which would
// otherwise reassign a credential by naming it in someone else's save.
func TestAnAttachedTunnelKeyCannotBeMoved(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	store := confruntime.NewMcpTunnelStore(txDB)

	connectionID := tunnelConnection(t, txDB)
	first := subscription(t, txDB, connectionID, "dev")
	second := subscription(t, txDB, connectionID, "prod")

	var keyID configuration.McpConnectionTunnelKeyID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		key, _, err := store.CreateTunnelKey(ctx, optional.Of(first.ID), "ci", optional.Optional[time.Time]{})
		if err != nil {
			return struct{}{}, err
		}
		keyID = key.ID
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, store.AttachTunnelKeys(ctx, second.ID, []configuration.McpConnectionTunnelKeyID{keyID})
	})
	if err == nil {
		t.Fatal("expected attaching an already attached key to be refused")
	}
}

// A key nothing claimed is discarded, and one that was attached is left alone.
func TestUnattachedTunnelKeysAreDiscarded(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	store := confruntime.NewMcpTunnelStore(txDB)

	connectionID := tunnelConnection(t, txDB)
	sub := subscription(t, txDB, connectionID, "dev")

	var unattached, attached configuration.McpConnectionTunnelKeyID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		orphan, _, err := store.CreateTunnelKey(ctx,
			optional.Optional[configuration.McpConnectionSubscriptionID]{}, "abandoned",
			optional.Optional[time.Time]{})
		if err != nil {
			return struct{}{}, err
		}
		unattached = orphan.ID

		kept, _, err := store.CreateTunnelKey(ctx, optional.Of(sub.ID), "kept", optional.Optional[time.Time]{})
		if err != nil {
			return struct{}{}, err
		}
		attached = kept.ID
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	keys := configuration.NewMcpConnectionTunnelKeyQueries(txDB)

	// A fresh unattached key survives: the grace period is what lets an operator
	// mint a key and then save the page.
	if err := store.DiscardUnattachedTunnelKeys(ctx); err != nil {
		t.Fatalf("DiscardUnattachedTunnelKeys: %v", err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnectionTunnelKey, error) {
		return keys.GetMcpConnectionTunnelKey(ctx, unattached)
	}); err != nil {
		t.Fatalf("a key inside the grace period should survive: %v", err)
	}

	// Past the grace period it is deleted, and the attached one is kept.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, keys.DeleteUnattachedMcpConnectionTunnelKeys(ctx, time.Now().Add(time.Hour))
	}); err != nil {
		t.Fatalf("DeleteUnattachedMcpConnectionTunnelKeys: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnectionTunnelKey, error) {
		return keys.GetMcpConnectionTunnelKey(ctx, unattached)
	}); err == nil {
		t.Fatal("expected the abandoned key to be discarded")
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnectionTunnelKey, error) {
		return keys.GetMcpConnectionTunnelKey(ctx, attached)
	}); err != nil {
		t.Fatalf("an attached key must not be discarded: %v", err)
	}
}

// Deleting a subscription takes its keys with it, so a revoked route leaves no
// working credentials behind.
func TestDeletingASubscriptionRemovesItsKeys(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	store := confruntime.NewMcpTunnelStore(txDB)

	connectionID := tunnelConnection(t, txDB)
	sub := subscription(t, txDB, connectionID, "dev")

	credential, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
		_, credential, err := store.CreateTunnelKey(ctx, optional.Of(sub.ID), "ci", optional.Optional[time.Time]{})
		return credential, err
	})
	if err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		subs := configuration.NewMcpConnectionSubscriptionQueries(txDB)
		return struct{}{}, subs.DeleteMcpConnectionSubscription(ctx, sub.ID)
	}); err != nil {
		t.Fatalf("DeleteMcpConnectionSubscription: %v", err)
	}

	kid, secret, _, err := mcp.ParseTunnelKey(credential)
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if _, err := store.ResolveTunnelKey(ctx, kid, secret); !errors.Is(err, mcp.ErrTunnelKeyInvalid) {
		t.Fatalf("a key whose subscription is gone must not resolve, got %v", err)
	}
}
