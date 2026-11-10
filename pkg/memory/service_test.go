package memory_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mnemonic"
	mnemonicsqlite "github.com/partite-ai/mnemonic/store/sqlite"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

var registerStdlibOnce sync.Once

func setupConfigDB(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + filepath.Join(t.TempDir(), "config.db") + "?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("migrate: %v", err)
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

	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}

func setupService(t *testing.T, db *tx.DB) *memory.Service {
	t.Helper()
	store, err := mnemonicsqlite.Open(t.Context(), filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	svc, err := memory.New(t.Context(), store,
		confruntime.NewMemoryConfiguration(db, credential.NewStoreService(credential.NewMemoryStore(), nil)),
		memory.NewWorkers(0, 0, 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { svc.Close() })
	return svc
}

func TestRemoveTakesThePartition(t *testing.T) {
	ctx := t.Context()
	db := setupConfigDB(t)
	svc := setupService(t, db)

	stores := configuration.NewMemoryStoreQueries(db)
	store, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{Name: "support"})
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	// A store that nothing was ingested into has no partition, and removing
	// it is not an error.
	if err := svc.Remove(ctx, memory.StoreID(store.ID.ExternalRepresentation())); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := svc.Remove(ctx, memory.StoreID(store.ID.ExternalRepresentation())); err != nil {
		t.Errorf("second Remove: %v", err)
	}
}

// seedModelProfile writes a provider and one model profile under it, and
// returns the identity of the profile.
func seedModelProfile(ctx context.Context, t *testing.T, db *tx.DB) configuration.ModelProfileID {
	t.Helper()
	providers := configuration.NewModelProviderQueries(db)
	profiles := configuration.NewModelProfileQueries(db)

	profile, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		provider, err := providers.CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "anthropic",
			ProviderType:   configuration.ModelProviderTypeAnthropic,
			ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
		})
		if err != nil {
			return nil, err
		}
		return profiles.CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name:          "extract",
			ProviderID:    provider.ID,
			ProfileConfig: json.RawMessage(`{"model":"claude-sonnet-5","maxTokens":4096}`),
		})
	})
	if err != nil {
		t.Fatalf("seed model profile: %v", err)
	}
	return profile.ID
}

// The scopes of a store reach the engine by the layer that reads them: a scope
// whose extraction is off is left out of what a planning run of extraction is
// given, and the engine reads that as a scope it does not run.
func TestTheScopesOfAStoreAreSplitByLayer(t *testing.T) {
	ctx := t.Context()
	db := setupConfigDB(t)
	svc := setupService(t, db)

	stores := configuration.NewMemoryStoreQueries(db)
	scopes := configuration.NewMemoryStoreScopeQueries(db)
	profileID := seedModelProfile(ctx, t, db)

	store, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		store, err := stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{})
		if err != nil {
			return nil, err
		}
		for _, scope := range []*configuration.MemoryStoreScopeCreateParams{
			{
				MemoryStoreID:            store.ID,
				Kind:                     configuration.MemoryStoreScopeKindUnsliced,
				Key:                      "scope",
				Value:                    "all",
				Match:                    "team",
				ExtractionEnabled:        true,
				ExtractionPrompt:         optional.Of("take the orders"),
				ExtractionModelProfileID: optional.Of(profileID),
			},
			{
				MemoryStoreID:               store.ID,
				Kind:                        configuration.MemoryStoreScopeKindSliced,
				Key:                         "team",
				Match:                       "team",
				ConsolidationEnabled:        true,
				ConsolidationModelProfileID: optional.Of(profileID),
			},
		} {
			if _, err := scopes.CreateMemoryStoreScope(ctx, scope); err != nil {
				return nil, err
			}
		}
		return store, nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	got, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (memory.Scopes, error) {
		return svc.ScopesOf(ctx, memory.StoreID(store.ID.ExternalRepresentation()))
	})
	if err != nil {
		t.Fatalf("ScopesOf: %v", err)
	}
	if len(got.Extract) != 1 || got.Extract[0].Key != "scope" {
		t.Errorf("the scopes that extract are %+v, want the unsliced one", got.Extract)
	}
	if len(got.Consolidate) != 1 || got.Consolidate[0].Key != "team" {
		t.Errorf("the scopes that consolidate are %+v, want the sliced one", got.Consolidate)
	}
	if len(got.All()) != 2 {
		t.Errorf("%d scopes in all, want both", len(got.All()))
	}

	// An unsliced scope carries its value and its match; a sliced scope carries
	// the match it slices by and no value of its own.
	unsliced := got.Extract[0]
	if unsliced.Kind != mnemonic.ScopeUnsliced || unsliced.Value != "all" || unsliced.Match != "team" {
		t.Errorf("the unsliced scope is %+v, want its value and its match", unsliced)
	}
	if unsliced.ExtractionInstructions != "take the orders" {
		t.Errorf("the unsliced scope asks %q of its model", unsliced.ExtractionInstructions)
	}
	if unsliced.ExtractionModel != profileID.ExternalRepresentation() {
		t.Errorf("the unsliced scope extracts on %q, want the profile it names", unsliced.ExtractionModel)
	}
	sliced := got.Consolidate[0]
	if sliced.Kind != mnemonic.ScopeSliced || sliced.Value != "" || sliced.Match != "team" {
		t.Errorf("the sliced scope is %+v, want the match it slices by and no value", sliced)
	}
}

// memoryProfilesOf turns the profile rows a test wrote into the ones the engine
// reads. It is what the runtime adapter does, in the small.
func memoryProfilesOf(rows ...*configuration.MemoryInteractionProfile) []*memory.InteractionProfile {
	out := make([]*memory.InteractionProfile, len(rows))
	for i, row := range rows {
		out[i] = &memory.InteractionProfile{
			ID:                  memory.InteractionProfileID(row.ID.ExternalRepresentation()),
			Name:                row.Name,
			ConversationHistory: row.ConversationHistory,
			ContextInjections:   row.ContextInjections,
			QueryTools:          row.QueryTools,
			WriteTools:          row.WriteTools,
			AllowExpansion:      row.AllowExpansion,
		}
	}
	return out
}

// profileRowID reads a profile identity back as the row identity it came from,
// which a test needs to write that row again.
func profileRowID(t *testing.T, id memory.InteractionProfileID) configuration.MemoryInteractionProfileID {
	t.Helper()
	rowID, err := common.ParseID[configuration.MemoryInteractionProfile](string(id))
	if err != nil {
		t.Fatalf("the profile id %q: %v", id, err)
	}
	return rowID
}
