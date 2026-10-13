package runtime

import (
	"context"
	"fmt"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// The memory planner reads every store to plan it. More stores than one page
// holds come back in full, each once.
func TestStoresReadsEveryStore(t *testing.T) {
	db := migratedTestDB(t)
	ctx := context.Background()

	count := memoryStorePage + 1
	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		stores := configuration.NewMemoryStoreQueries(db)
		for i := range count {
			if _, err := stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{
				Name:                       fmt.Sprintf("store-%03d", i),
				ExtractIntervalSeconds:     3600,
				ConsolidateIntervalSeconds: 3600,
			}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	stores, err := NewMemoryConfiguration(db, credential.NewStoreService(credential.NewMemoryStore(), nil)).Stores(ctx)
	if err != nil {
		t.Fatalf("Stores() = %v", err)
	}
	if len(stores) != count {
		t.Fatalf("read %d stores, want %d", len(stores), count)
	}
	seen := make(map[string]bool, count)
	for _, s := range stores {
		if seen[s.Name] {
			t.Errorf("store %s was read twice", s.Name)
		}
		seen[s.Name] = true
	}
}

func TestStoresReadsNoneWhenThereAreNone(t *testing.T) {
	stores, err := NewMemoryConfiguration(migratedTestDB(t), credential.NewStoreService(credential.NewMemoryStore(), nil)).Stores(context.Background())
	if err != nil || len(stores) != 0 {
		t.Errorf("Stores() = %v, %v; want none", stores, err)
	}
}
