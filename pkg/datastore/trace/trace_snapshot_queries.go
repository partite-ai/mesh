package trace

import (
	"context"

	"github.com/partite-ai/modelg"
)

// GetSnapshotIDByHash returns the snapshot with a hash. On Postgres it locks
// the snapshot until the transaction ends, so the sweep of unused snapshots
// doesn't delete it while a trace is being started on it.
func (q TraceSnapshotQueries) GetSnapshotIDByHash(ctx context.Context, hash string) (*TraceSnapshotID, error) {
	var lock LockMode
	if _, ok := modelg.Unwrap[*modelg.PgxDB](q.getDb()); ok {
		lock = LockModeForKeyShare
	}
	return q.getSnapshotIDByHash(ctx, hash, lock)
}

// DeleteUnusedSnapshots deletes the snapshots no trace uses. On Postgres it
// skips a snapshot a trace is being started on: one that a lookup by hash has
// locked. When it deletes one first, the lookup does not find it, so the trace
// gets a snapshot of its own.
func (q TraceSnapshotQueries) DeleteUnusedSnapshots(ctx context.Context) error {
	var lock LockMode
	if _, ok := modelg.Unwrap[*modelg.PgxDB](q.getDb()); ok {
		lock = LockModeForUpdateSkipLocked
	}
	return q.deleteUnusedSnapshots(ctx, lock)
}
