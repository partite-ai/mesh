package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite/sqlitex"
)

// The tests use their own table so changes to application models or
// migrations do not break them.
func setup(t *testing.T) (*tx.DB, changenotifier.ChangeNotifier) {
	t.Helper()

	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/waker.db", sqlitex.PoolOptions{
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

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	txDB := tx.NewDB(txp)

	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := txDB.Exec(ctx, "CREATE TABLE waker_test (id INTEGER PRIMARY KEY, name TEXT NOT NULL)")
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("create table: %v", err)
	}

	return txDB, txp.ChangeNotifier()
}

func insertRow(t *testing.T, txDB *tx.DB, name string) {
	t.Helper()
	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := txDB.Exec(ctx, "INSERT INTO waker_test (name) VALUES (?)", name)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("insert row: %v", err)
	}
}

func waitWithTimeout(t *testing.T, w changenotifier.Watcher, d time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return w.Wait(ctx)
}

func TestWakeOnMatchingInsert(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")
	defer w.Close()

	insertRow(t, txDB, "uploads")

	if err := waitWithTimeout(t, w, 2*time.Second); err != nil {
		t.Fatalf("expected wake, got %v", err)
	}
}

func TestNoWakeWhenFilterDoesNotMatch(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test",
		changenotifier.StringEq("name", "other"))
	defer w.Close()

	insertRow(t, txDB, "uploads")

	if err := waitWithTimeout(t, w, 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout, got %v", err)
	}
}

func TestWakeStaysPendingWhileNotWaiting(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")
	defer w.Close()

	// Commit BEFORE calling Wait: the wake must stay pending.
	insertRow(t, txDB, "uploads")

	if err := waitWithTimeout(t, w, 100*time.Millisecond); err != nil {
		t.Fatalf("expected pending wake, got %v", err)
	}
}

func TestManyChangesCoalesceIntoOneWake(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")
	defer w.Close()

	insertRow(t, txDB, "a")
	insertRow(t, txDB, "b")
	insertRow(t, txDB, "c")

	if err := waitWithTimeout(t, w, 2*time.Second); err != nil {
		t.Fatalf("expected first wake, got %v", err)
	}
	// All three commits happened before the first Wait, which consumed
	// the single pending wake they coalesced into, so no further wake
	// is pending.
	if err := waitWithTimeout(t, w, 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected no pending wake, got %v", err)
	}
}

func TestNoWakeOnRollback(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")
	defer w.Close()

	sentinel := errors.New("force rollback")
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		if _, err := txDB.Exec(ctx, "INSERT INTO waker_test (name) VALUES (?)", "doomed"); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected forced rollback, got %v", err)
	}

	if err := waitWithTimeout(t, w, 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected no wake after rollback, got %v", err)
	}
}

func TestWaitAfterCloseReturnsError(t *testing.T) {
	_, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")
	w.Close()

	if err := waitWithTimeout(t, w, time.Second); !errors.Is(err, changenotifier.ErrWatcherClosed) {
		t.Fatalf("expected ErrWatcherClosed, got %v", err)
	}
}

func TestCloseUnblocksBlockedWait(t *testing.T) {
	_, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test")

	errCh := make(chan error, 1)
	go func() {
		errCh <- w.Wait(context.Background())
	}()

	time.Sleep(50 * time.Millisecond)
	w.Close()

	select {
	case err := <-errCh:
		if !errors.Is(err, changenotifier.ErrWatcherClosed) {
			t.Fatalf("expected ErrWatcherClosed, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not unblock a blocked Wait")
	}
}

type failingFilter struct{}

func (failingFilter) Matches(event changenotifier.Event) (bool, error) {
	return false, errors.New("filter broke")
}

func TestFilterErrorFailsOpen(t *testing.T) {
	txDB, cn := setup(t)
	w := cn.Watch(changenotifier.EventTypeInsert, "waker_test", failingFilter{})
	defer w.Close()

	insertRow(t, txDB, "uploads")

	if err := waitWithTimeout(t, w, 2*time.Second); err != nil {
		t.Fatalf("expected fail-open wake, got %v", err)
	}
}
