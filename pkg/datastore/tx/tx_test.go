package tx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

var errRolledBack = errors.New("rolled back")

// A callback registered for rollback runs once when its transaction ends
// without committing, and not when it commits. One registered in a nested
// transaction runs when that rolls back, or, once it commits, when its parent
// rolls back. One registered through a transaction that was joined runs with
// the transaction that owns it.
func TestCallbacksRunAfterARollback(t *testing.T) {
	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/tx.db", sqlitex.PoolOptions{PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	ctx := t.Context()

	// run runs inner inside an outer transaction, nested in it when nested
	// is set, and reports how many times the callback inner registered ran.
	run := func(nested, innerFails, outerFails bool) int {
		t.Helper()
		calls := 0
		var innerOpts *tx.Opts
		if nested {
			innerOpts = &tx.Opts{NestedTransaction: true}
		}
		_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
			_, err := tx.DoTx(ctx, db, innerOpts, func(ctx context.Context) (struct{}, error) {
				if err := db.CallAfterRollback(ctx, func() { calls++ }); err != nil {
					t.Fatal(err)
				}
				if innerFails {
					return struct{}{}, errRolledBack
				}
				return struct{}{}, nil
			})
			if err != nil && !nested {
				return struct{}{}, err
			}
			if outerFails {
				return struct{}{}, errRolledBack
			}
			return struct{}{}, nil
		})
		if err != nil && !errors.Is(err, errRolledBack) {
			t.Fatal(err)
		}
		return calls
	}

	for _, tc := range []struct {
		name                           string
		nested, innerFails, outerFails bool
		calls                          int
	}{
		{"committed", false, false, false, 0},
		{"rolled back", false, false, true, 1},
		{"rolled back through a joined transaction", false, true, false, 1},
		{"nested and rolled back, with its parent committed", true, true, false, 1},
		{"nested and committed, with its parent rolled back", true, false, true, 1},
		{"nested and committed, with its parent committed", true, false, false, 0},
	} {
		if calls := run(tc.nested, tc.innerFails, tc.outerFails); calls != tc.calls {
			t.Errorf("%s: the callback ran %d times, want %d", tc.name, calls, tc.calls)
		}
	}

	if err := db.CallAfterRollback(ctx, func() {}); err == nil {
		t.Error("a callback was registered with no transaction")
	}
}

// A callback registered for commit runs once when its outermost transaction
// commits, and not when anything it is in rolls back.
func TestCallbacksRunAfterACommit(t *testing.T) {
	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/tx.db", sqlitex.PoolOptions{PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	ctx := t.Context()

	run := func(nested, innerFails, outerFails bool) int {
		t.Helper()
		calls := 0
		var innerOpts *tx.Opts
		if nested {
			innerOpts = &tx.Opts{NestedTransaction: true}
		}
		_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
			_, err := tx.DoTx(ctx, db, innerOpts, func(ctx context.Context) (struct{}, error) {
				if err := db.CallAfterCommit(ctx, func() { calls++ }); err != nil {
					t.Fatal(err)
				}
				if innerFails {
					return struct{}{}, errRolledBack
				}
				return struct{}{}, nil
			})
			if err != nil && !nested {
				return struct{}{}, err
			}
			if outerFails {
				return struct{}{}, errRolledBack
			}
			return struct{}{}, nil
		})
		if err != nil && !errors.Is(err, errRolledBack) {
			t.Fatal(err)
		}
		return calls
	}

	for _, tc := range []struct {
		name                           string
		nested, innerFails, outerFails bool
		calls                          int
	}{
		{"committed", false, false, false, 1},
		{"rolled back", false, false, true, 0},
		{"rolled back through a joined transaction", false, true, false, 0},
		{"nested and rolled back, with its parent committed", true, true, false, 0},
		{"nested and committed, with its parent rolled back", true, false, true, 0},
		{"nested and committed, with its parent committed", true, false, false, 1},
	} {
		if calls := run(tc.nested, tc.innerFails, tc.outerFails); calls != tc.calls {
			t.Errorf("%s: the callback ran %d times, want %d", tc.name, calls, tc.calls)
		}
	}

	if err := db.CallAfterCommit(ctx, func() {}); err == nil {
		t.Error("a callback was registered with no transaction")
	}
}
