// Package cleanup runs the background drain for deleted workspaces.
// Deleting a Workspace via GraphQL only enqueues a row in
// workspace_pending_delete and removes the metadata row; this worker
// purges the workspace's global KV values and files on its own cadence so
// expensive IO never lands on the delete hotpath. A conversation-scoped
// workspace's values and files are deleted after its conversation is deleted,
// by the conversation cleanup in pkg/retention.
package cleanup

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
)

const (
	defaultInterval    = 30 * time.Second
	defaultBatchSize   = 16
	defaultRetryAfter  = 2 * time.Minute
	defaultMaxAttempts = 20
	defaultStartupSkew = 5 * time.Second
)

// Config tunes the worker. Zero values pick sensible defaults; an
// explicit value overrides.
type Config struct {
	Interval    time.Duration
	BatchSize   int
	RetryAfter  time.Duration
	MaxAttempts int
}

// KVDrainer is the narrow slice of conversation.WorkspaceKVQueries the
// worker uses to purge a deleted workspace's global values. Defined as an
// interface so tests can inject a failing implementation; the concrete
// conversation.WorkspaceKVQueries satisfies it without changes.
type KVDrainer interface {
	DeleteGlobalByWorkspaceID(ctx context.Context, workspaceID string) error
}

// Worker holds the dependencies for one drain loop. The same Worker
// instance is reused across ticks. Run blocks until ctx is cancelled.
type Worker struct {
	db        *tx.DB
	pending   configuration.WorkspacePendingDeleteQueries
	kvq       KVDrainer
	fsBackend filestore.Backend
	cfg       Config
}

// NewWorker constructs the worker. fsBackend may be nil if the filestore
// is not enabled; in that case the worker still drains KV rows and
// removes the row, just without touching disk.
func NewWorker(db *tx.DB, pending configuration.WorkspacePendingDeleteQueries, kvq KVDrainer, fsBackend filestore.Backend, cfg Config) *Worker {
	if cfg.Interval == 0 {
		cfg.Interval = defaultInterval
	}
	if cfg.BatchSize == 0 {
		cfg.BatchSize = defaultBatchSize
	}
	if cfg.RetryAfter == 0 {
		cfg.RetryAfter = defaultRetryAfter
	}
	if cfg.MaxAttempts == 0 {
		cfg.MaxAttempts = defaultMaxAttempts
	}
	return &Worker{db: db, pending: pending, kvq: kvq, fsBackend: fsBackend, cfg: cfg}
}

// Run blocks until ctx is cancelled. Each tick claims up to BatchSize
// pending deletes that either have never been attempted or were last
// attempted before now-RetryAfter; each is processed in its own short
// tx. Failures bump attempts and record last_error; a row that reaches
// MaxAttempts is logged once and stays in the table for an operator, and
// isn't claimed again.
func (w *Worker) Run(ctx context.Context) {
	// Stagger the first tick so multiple binaries that share a DB don't
	// all hit it at once on startup.
	first := time.NewTimer(defaultStartupSkew)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
	}

	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce processes one batch of pending-delete rows. Exported so tests
// and on-demand drains (e.g. operator-triggered cleanup) can invoke a
// single sweep without waiting for the timer.
func (w *Worker) RunOnce(ctx context.Context) {
	cutoff := time.Now().Add(-w.cfg.RetryAfter)
	rows, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) ([]*configuration.WorkspacePendingDelete, error) {
		return w.pending.ClaimWorkspacePendingDeletes(ctx, cutoff, w.cfg.MaxAttempts, w.cfg.BatchSize)
	})
	if err != nil {
		log.Error(ctx, "workspace pending delete: claim failed", "error", err)
		return
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return
		}
		if err := w.process(ctx, row); err != nil {
			// process() already records the failure to the DB; just log.
			log.Error(ctx, "workspace pending delete: process failed",
				"id", row.ID,
				"workspace_id", row.WorkspaceID,
				"attempts", row.Attempts+1,
				"error", err)
		}
	}
}

// process drains one pending-delete row. KV deletion runs in the same
// tx as the row removal (so a successful KV purge is durable with the
// queue cleanup); FS removal happens after the tx commits, since file
// IO can't be transactional anyway.
func (w *Worker) process(ctx context.Context, row *configuration.WorkspacePendingDelete) error {
	storageKey := workspace.StorageKey(row.WorkspaceID)
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		if err := w.kvq.DeleteGlobalByWorkspaceID(ctx, storageKey); err != nil {
			return struct{}{}, fmt.Errorf("kv purge: %w", err)
		}
		if err := w.pending.DeleteWorkspacePendingDelete(ctx, row.ID); err != nil {
			return struct{}{}, fmt.Errorf("dequeue: %w", err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		w.markFailed(ctx, row.ID, err)
		if row.Attempts+1 >= w.cfg.MaxAttempts {
			log.Error(ctx, "workspace pending delete: max attempts reached, row stuck; it won't be tried again",
				"id", row.ID, "workspace_id", row.WorkspaceID, "attempts", row.Attempts+1)
		}
		return err
	}

	// FS removal is best-effort *after* the row has been dequeued: at
	// worst a future operator removes the dir manually. Doing it inside
	// the tx would risk leaving orphan files on a tx commit failure
	// after the rm succeeded.
	if w.fsBackend != nil {
		if err := w.fsBackend.RemoveNamespace(ctx, workspace.GlobalFilesNamespace(storageKey)); err != nil {
			log.Error(ctx, "workspace pending delete: fs removal after kv drain failed",
				"workspace_id", row.WorkspaceID, "scope", row.Scope, "error", err)
			// Not re-enqueued: a partial-success row stuck forever
			// would be worse than a stale fs subtree. The error is
			// surfaced via logs for an operator.
		}
	}
	return nil
}

func (w *Worker) markFailed(ctx context.Context, id configuration.WorkspacePendingDeleteID, err error) {
	_, txErr := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.pending.MarkWorkspacePendingDeleteFailed(ctx, id, err.Error())
	})
	if txErr != nil {
		log.Error(ctx, "workspace pending delete: failed to mark failure",
			"id", id, "original_error", err, "mark_error", txErr)
	}
}
