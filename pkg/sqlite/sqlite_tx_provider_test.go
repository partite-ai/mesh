package sqlite_test

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// Writers and readers share a small pool, so a connection a writer gives back
// is soon taken by a reader. The writer's session must already be deleted by
// then.
func TestWritesWithReadersOnASmallPool(t *testing.T) {
	txDB, _ := setup(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 200 {
				insertRow(t, txDB, fmt.Sprintf("w%d-%d", w, i))
			}
		})
	}
	for range 4 {
		wg.Go(func() {
			for range 400 {
				_, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (int, error) {
					var n int
					for row, err := range txDB.Query(ctx, "SELECT count(*) FROM waker_test") {
						if err != nil {
							return 0, err
						}
						if err := row.Scan(&n); err != nil {
							return 0, err
						}
					}
					return n, nil
				})
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
			}
		})
	}
	wg.Wait()

	// A session that was never deleted panics in its finalizer.
	runtime.GC()
	runtime.GC()
}
