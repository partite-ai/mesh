package particle

import (
	"context"

	creds "github.com/partite-ai/particles/credentials"
	kvpkg "github.com/partite-ai/particles/kv"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A running particle's KV writes commit as it makes them, the way a write to
// a file does, and a token it refreshes stays stored whatever happens to the
// work that ran it. So while a tool runs, each operation on its stores runs
// in a transaction of its own; no other transaction is open then.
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

// credentialsInOwnTransactions runs each operation of a credential store in
// its own transaction.
type credentialsInOwnTransactions struct {
	db    *tx.DB
	store creds.Store
}

var _ creds.Store = (*credentialsInOwnTransactions)(nil)

func (s *credentialsInOwnTransactions) Put(ctx context.Context, name, method string, meta creds.Metadata, secrets ...creds.Secret) (creds.Descriptor, error) {
	return tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (creds.Descriptor, error) {
		return s.store.Put(ctx, name, method, meta, secrets...)
	})
}

func (s *credentialsInOwnTransactions) GetByName(ctx context.Context, name string) (creds.Descriptor, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) (creds.Descriptor, error) {
		return s.store.GetByName(ctx, name)
	})
}

func (s *credentialsInOwnTransactions) GetByID(ctx context.Context, id string) (creds.Descriptor, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) (creds.Descriptor, error) {
		return s.store.GetByID(ctx, id)
	})
}

func (s *credentialsInOwnTransactions) List(ctx context.Context) ([]creds.ListEntry, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) ([]creds.ListEntry, error) {
		return s.store.List(ctx)
	})
}

func (s *credentialsInOwnTransactions) Delete(ctx context.Context, id string) error {
	_, err := tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.store.Delete(ctx, id)
	})
	return err
}

func (s *credentialsInOwnTransactions) ConfiguredMethod(ctx context.Context, name string) (string, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) (string, error) {
		return s.store.ConfiguredMethod(ctx, name)
	})
}

func (s *credentialsInOwnTransactions) ReadSecret(ctx context.Context, id string, role creds.SecretRole) ([]byte, error) {
	return tx.DoTx(ctx, s.db, ownReadTransaction, func(ctx context.Context) ([]byte, error) {
		return s.store.ReadSecret(ctx, id, role)
	})
}

func (s *credentialsInOwnTransactions) WriteSecrets(ctx context.Context, id string, secrets ...creds.Secret) error {
	_, err := tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.store.WriteSecrets(ctx, id, secrets...)
	})
	return err
}

func (s *credentialsInOwnTransactions) DeleteSecret(ctx context.Context, id string, role creds.SecretRole) error {
	_, err := tx.DoTx(ctx, s.db, ownWriteTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.store.DeleteSecret(ctx, id, role)
	})
	return err
}
