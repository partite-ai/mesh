package graph

import (
	"context"
	"database/sql"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	_ "modernc.org/sqlite"
)

var registerSubscriptionStdlibOnce sync.Once

// subscriptionResolver builds the part of a Resolver the reconcile needs, against
// a real database.
func subscriptionResolver(t *testing.T) (*Resolver, *tx.DB) {
	t.Helper()
	registerSubscriptionStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/subs.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// The server keeps conversations in the same database.
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate conversation: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	txDB := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	blobBackend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobBackend.Close() })
	return &Resolver{
		db:                               txDB,
		blobs:                            blob.NewStore(txDB, configuration.NewBlobQueries(txDB), blobBackend, 64<<10),
		credentials:                      credential.NewStoreService(credential.NewMemoryStore(), nil),
		mcpConnectionSubscriptionQueries: configuration.NewMcpConnectionSubscriptionQueries(txDB),
		mcpConnectionTunnelKeyQueries:    configuration.NewMcpConnectionTunnelKeyQueries(txDB),
		mcpTunnelStore:                   confruntime.NewMcpTunnelStore(txDB),
	}, txDB
}

func subscriptionTestConnection(t *testing.T, txDB *tx.DB, name string) configuration.McpConnectionID {
	t.Helper()
	created, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.McpConnection, error) {
		connections := configuration.NewMcpConnectionQueries(txDB)
		return connections.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name:      name,
			Transport: &configuration.McpConnectionTransportTunnel{},
		})
	})
	if err != nil {
		t.Fatalf("CreateMcpConnection: %v", err)
	}
	return created.ID
}

func subscriptionSetting(id *configuration.McpConnectionSubscriptionID, name string, criteria ...*model.McpConnectionSubscriptionCriterionInput) *model.McpConnectionSubscriptionSettings {
	setting := &model.McpConnectionSubscriptionSettings{Name: name}
	if id != nil {
		setting.ID = graphql.OmittableOf(id)
	}
	if criteria != nil {
		setting.Criteria = graphql.OmittableOf(criteria)
	}
	return setting
}

func applied(t *testing.T, r *Resolver, txDB *tx.DB, connectionID configuration.McpConnectionID, settings []*model.McpConnectionSubscriptionSettings) []*configuration.McpConnectionSubscription {
	t.Helper()

	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.applySubscriptionSettings(ctx, connectionID, settings)
	}); err != nil {
		t.Fatalf("applySubscriptionSettings: %v", err)
	}

	found, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.McpConnectionSubscription, error) {
		return r.mcpConnectionSubscriptionQueries.FindMcpConnectionSubscriptions(ctx, connectionID)
	})
	if err != nil {
		t.Fatalf("FindMcpConnectionSubscriptions: %v", err)
	}
	return found
}

// One save creates, updates, reorders and deletes, so a page never has to issue a
// series of calls that can half-fail.
func TestApplySubscriptionSettingsReconcilesTheWholeSet(t *testing.T) {
	r, txDB := subscriptionResolver(t)
	connectionID := subscriptionTestConnection(t, txDB, "tunnel")

	// First save creates two. The list is a set, so what comes back is ordered by
	// creation rather than by where the caller put it.
	subs := applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{
		subscriptionSetting(nil, "dev", &model.McpConnectionSubscriptionCriterionInput{Name: "env", Value: "dev"}),
		subscriptionSetting(nil, "catch-all"),
	})
	if len(subs) != 2 {
		t.Fatalf("expected two subscriptions, got %d", len(subs))
	}
	if subs[0].Name != "dev" || subs[1].Name != "catch-all" {
		t.Fatalf("expected creation order, got %s, %s", subs[0].Name, subs[1].Name)
	}
	if len(subs[0].Criteria) != 1 || subs[0].Criteria[0].Value != "dev" {
		t.Fatalf("criteria not stored: %+v", subs[0].Criteria)
	}

	dev, catchAll := subs[0], subs[1]

	// A second save renames both. Supplying them in the other order changes
	// nothing, because subscriptions do not rank against each other.
	subs = applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{
		subscriptionSetting(&catchAll.ID, "everything"),
		subscriptionSetting(&dev.ID, "development", &model.McpConnectionSubscriptionCriterionInput{Name: "env", Value: "dev"}),
	})
	if len(subs) != 2 {
		t.Fatalf("expected two subscriptions, got %d", len(subs))
	}
	if subs[0].ID != dev.ID || subs[0].Name != "development" {
		t.Fatalf("expected the renamed dev first, got %s %q", subs[0].ID.ExternalRepresentation(), subs[0].Name)
	}
	if subs[1].ID != catchAll.ID || subs[1].Name != "everything" {
		t.Fatalf("expected the renamed catch-all second, got %s %q", subs[1].ID.ExternalRepresentation(), subs[1].Name)
	}

	// A subscription the list leaves out is deleted.
	subs = applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{
		subscriptionSetting(&dev.ID, "development"),
	})
	if len(subs) != 1 || subs[0].ID != dev.ID {
		t.Fatalf("expected only the dev subscription to remain, got %d", len(subs))
	}
}

// Supplying an empty list removes every subscription, which is different from
// leaving the field out.
func TestApplySubscriptionSettingsDistinguishesEmptyFromAbsent(t *testing.T) {
	r, txDB := subscriptionResolver(t)
	connectionID := subscriptionTestConnection(t, txDB, "tunnel")

	applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{
		subscriptionSetting(nil, "dev"),
	})

	// Absent: unchanged.
	subs := applied(t, r, txDB, connectionID, nil)
	if len(subs) != 1 {
		t.Fatalf("omitting the field must leave subscriptions alone, got %d", len(subs))
	}

	// Empty: cleared.
	subs = applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{})
	if len(subs) != 0 {
		t.Fatalf("an empty list must clear subscriptions, got %d", len(subs))
	}
}

// Naming another connection's subscription would otherwise reassign it by side
// effect.
func TestApplySubscriptionSettingsRejectsAForeignSubscription(t *testing.T) {
	r, txDB := subscriptionResolver(t)
	mine := subscriptionTestConnection(t, txDB, "mine")
	theirs := subscriptionTestConnection(t, txDB, "theirs")

	others := applied(t, r, txDB, theirs, []*model.McpConnectionSubscriptionSettings{
		subscriptionSetting(nil, "theirs"),
	})

	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.applySubscriptionSettings(ctx, mine, []*model.McpConnectionSubscriptionSettings{
			subscriptionSetting(&others[0].ID, "stolen"),
		})
	})
	if err == nil {
		t.Fatal("expected naming another connection's subscription to be refused")
	}
	if !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("expected an ownership error, got %v", err)
	}
}

// A save can create a subscription and attach a key minted before it existed,
// which is what lets the secret be shown when it was asked for.
func TestApplySubscriptionSettingsAttachesKeys(t *testing.T) {
	r, txDB := subscriptionResolver(t)
	connectionID := subscriptionTestConnection(t, txDB, "tunnel")

	var keyID configuration.McpConnectionTunnelKeyID
	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		key, _, err := r.mcpTunnelStore.CreateTunnelKey(ctx, optional.Optional[configuration.McpConnectionSubscriptionID]{}, "laptop-bob", optional.Optional[time.Time]{})
		if err != nil {
			return struct{}{}, err
		}
		keyID = key.ID
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("CreateTunnelKey: %v", err)
	}

	setting := subscriptionSetting(nil, "dev")
	setting.TunnelKeyIDs = graphql.OmittableOf([]configuration.McpConnectionTunnelKeyID{keyID})

	subs := applied(t, r, txDB, connectionID, []*model.McpConnectionSubscriptionSettings{setting})
	if len(subs) != 1 {
		t.Fatalf("expected one subscription, got %d", len(subs))
	}

	keys, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.McpConnectionTunnelKey, error) {
		return r.mcpConnectionTunnelKeyQueries.FindMcpConnectionTunnelKeys(ctx, subs[0].ID)
	})
	if err != nil {
		t.Fatalf("FindMcpConnectionTunnelKeys: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != keyID {
		t.Fatalf("expected the key to be attached to the new subscription, got %d keys", len(keys))
	}
}
