package blob

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A PendingDelete is the key of content whose record was deleted, queued for
// its content to be deleted from the Backend.
type PendingDelete struct {
	ID       int64
	Key      string
	Attempts int
}

// A Queue is one datastore's queue of content to delete.
type Queue interface {
	// FindPendingDeletes returns up to limit queued keys, oldest first, that
	// were never tried or last tried before retryAfter.
	FindPendingDeletes(ctx context.Context, retryAfter time.Time, limit int) ([]*PendingDelete, error)
	DeletePendingDeletes(ctx context.Context, ids []int64) error
	MarkPendingDeletesFailed(ctx context.Context, ids []int64, lastError string) error
}

const (
	cleanupBatchSize = 100
	// cleanupRetryAfter is how long content that failed to be deleted waits
	// before it is tried again.
	cleanupRetryAfter = 2 * time.Minute
)

// A Cleanup deletes the content of deleted records from the Backend.
type Cleanup struct {
	db      *tx.DB
	queue   Queue
	backend Backend
}

func NewCleanup(db *tx.DB, queue Queue, backend Backend) *Cleanup {
	return &Cleanup{db: db, queue: queue, backend: backend}
}

// Run deletes the queued content a batch at a time, until a batch comes back
// short. When some content can't be deleted, the failure is recorded and the
// run stops, so a Backend that is down isn't asked again at once.
func (c *Cleanup) Run(ctx context.Context) error {
	for {
		queued, err := tx.DoTx(ctx, c.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*PendingDelete, error) {
			return c.queue.FindPendingDeletes(ctx, time.Now().Add(-cleanupRetryAfter), cleanupBatchSize)
		})
		if err != nil {
			return fmt.Errorf("find content to delete: %w", err)
		}
		if len(queued) == 0 {
			return nil
		}
		keys := make([]string, len(queued))
		for i, pending := range queued {
			keys[i] = pending.Key
		}
		failedKeys, deleteErr := c.backend.DeleteBlobs(ctx, keys)
		if len(failedKeys) > 0 && deleteErr == nil {
			deleteErr = errors.New("the blob store didn't say why")
		}
		failed := make(map[string]bool, len(failedKeys))
		for _, key := range failedKeys {
			failed[key] = true
		}
		var deletedIDs, failedIDs []int64
		for _, pending := range queued {
			if failed[pending.Key] {
				failedIDs = append(failedIDs, pending.ID)
			} else {
				deletedIDs = append(deletedIDs, pending.ID)
			}
		}
		if _, err := tx.DoTx(ctx, c.db, nil, func(ctx context.Context) (struct{}, error) {
			if len(deletedIDs) > 0 {
				if err := c.queue.DeletePendingDeletes(ctx, deletedIDs); err != nil {
					return struct{}{}, err
				}
			}
			if len(failedIDs) > 0 {
				return struct{}{}, c.queue.MarkPendingDeletesFailed(ctx, failedIDs, deleteErr.Error())
			}
			return struct{}{}, nil
		}); err != nil {
			return fmt.Errorf("record deleted content: %w", err)
		}
		if len(failedIDs) > 0 {
			return fmt.Errorf("delete content: %w", deleteErr)
		}
		if len(queued) < cleanupBatchSize {
			return nil
		}
	}
}
