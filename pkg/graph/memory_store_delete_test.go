package graph

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
	mnemonicsqlite "github.com/partite-ai/mnemonic/store/sqlite"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/memory"
)

// memoryTestResolver is a Resolver with every configuration query and a
// memory service, and the store the memory service writes to.
func memoryTestResolver(t *testing.T) (*Resolver, *memory.Service, store.Store) {
	t.Helper()
	base, txDB := subscriptionResolver(t)
	memoryStore, err := mnemonicsqlite.Open(t.Context(), filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open the memory store: %v", err)
	}
	t.Cleanup(func() { memoryStore.Close() })
	svc, err := memory.New(t.Context(), memoryStore, confruntime.NewMemoryConfiguration(txDB, base.credentials),
		memory.NewWorkers(0, 0, 0))
	if err != nil {
		t.Fatalf("open the memory service: %v", err)
	}
	t.Cleanup(func() { svc.Close() })
	r := NewResolver(txDB, base.credentials, nil, nil, nil, "", nil, nil, nil, nil, nil, nil, nil, svc, convruntime.NewConversationStore(txDB, nil, nil), &authz.AllowAllScopeChecker{}, base.blobs)
	testTransfers.Store(r, transfersOf(t, base))
	return r, svc, memoryStore
}

// putDocument writes one document into the memory of a store.
func putDocument(t *testing.T, memoryStore store.Store, id common.EntityID[configuration.MemoryStore]) {
	t.Helper()
	err := memoryStore.Write(t.Context(), store.Partition(id.ExternalRepresentation()), func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "doc-1", Format: store.FormatText, Time: time.Now()})
		return err
	})
	if err != nil {
		t.Fatalf("put a document: %v", err)
	}
}

func documentCount(t *testing.T, svc *memory.Service, id common.EntityID[configuration.MemoryStore]) int {
	t.Helper()
	n, err := svc.Engine().CountDocuments(t.Context(), mnemonic.Partition(id.ExternalRepresentation()), mnemonic.DocumentSearch{})
	if errors.Is(err, mnemonic.ErrNotFound) {
		return 0
	}
	if err != nil {
		t.Fatalf("count documents: %v", err)
	}
	return n
}

// Deleting a store removes its memory. Deleting a store the caller can't see,
// because it doesn't exist or belongs to someone else, leaves the memory kept
// under its ID alone, and the store isn't reported deleted.
func TestDeletingAMemoryStoreRemovesOnlyTheMemoryOfAStoreItCanSee(t *testing.T) {
	r, svc, memoryStore := memoryTestResolver(t)
	txDB := r.db

	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return configuration.NewMemoryStoreQueries(txDB).CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{Name: "support"})
	})
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	unseen := common.EntityID[configuration.MemoryStore](created.ID + 1000)
	putDocument(t, memoryStore, created.ID)
	putDocument(t, memoryStore, unseen)

	deleted, err := inTx(t, txDB, func(ctx context.Context) (*model.DeleteResults, error) {
		return r.Mutation().DeleteMemoryStores(ctx, []common.EntityID[configuration.MemoryStore]{created.ID, unseen})
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}

	if len(deleted.Ids) != 1 || deleted.Ids[0] != created.ID.ExternalRepresentation() {
		t.Errorf("deleted %v, want only %s", deleted.Ids, created.ID.ExternalRepresentation())
	}
	if n := documentCount(t, svc, created.ID); n != 0 {
		t.Errorf("the deleted store still has %d documents, want 0", n)
	}
	if n := documentCount(t, svc, unseen); n != 1 {
		t.Errorf("the store the caller can't see has %d documents, want its 1 kept", n)
	}
}

// A recall gets no transaction, so it runs with none open, as the server
// runs it: the store is read in a transaction of its own, and the engine reads
// the configuration it needs in its own.
func TestARecallRunsWithNoTransactionOpen(t *testing.T) {
	r, _, memoryStore := memoryTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return configuration.NewMemoryStoreQueries(r.db).CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{Name: "support"})
	})
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	putDocument(t, memoryStore, created.ID)

	query := "refunds"
	if _, err := r.Query().MemoryRecall(context.Background(), created.ID, &query, nil, nil, nil, 1000, false, nil); err != nil {
		t.Fatalf("MemoryRecall: %v", err)
	}
}
