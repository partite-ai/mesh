package particle

import (
	"context"

	kvpkg "github.com/partite-ai/particles/kv"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A running particle's KV writes commit as it makes them, the way a write to
// a file does. So while a tool runs, each operation on its KV runs in a
// transaction of its own; no other transaction is open then.
var (
	ownReadTransaction  = &tx.Opts{ForceNewTransaction: true, ReadOnly: true}
	ownWriteTransaction = &tx.Opts{ForceNewTransaction: true}
)

// kvInOwnTransactions runs each operation of a KV store in its own
// transaction.
type kvInOwnTransactions struct {
	db    *tx.DB
	store kvpkg.Store
}

var _ kvpkg.Store = (*kvInOwnTransactions)(nil)

type kvGet struct {
	value string
	found bool
}

func (s *kvInOwnTransactions) Get(ctx context.Context, key string) (string, bool, error) {
	got, err := tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) (kvGet, error) {
		value, found, err := s.store.Get(ctx, key)
		return kvGet{value: value, found: found}, err
	})
	return got.value, got.found, err
}

func (s *kvInOwnTransactions) Set(ctx context.Context, key, value string) error {
	_, err := tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.store.Set(ctx, key, value)
	})
	return err
}

func (s *kvInOwnTransactions) Delete(ctx context.Context, key string) error {
	_, err := tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.store.Delete(ctx, key)
	})
	return err
}

func (s *kvInOwnTransactions) List(ctx context.Context, prefix string) ([]string, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) ([]string, error) {
		return s.store.List(ctx, prefix)
	})
}
