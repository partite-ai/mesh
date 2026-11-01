// Package retention deletes conversations and traces that have not been used
// for longer than they are kept, and removes what deleted conversations leave
// behind: their workspace data, and assets no resource is held in.
package retention

import (
	"context"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	tracedb "github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
)

const (
	interval    = time.Minute
	startupSkew = 5 * time.Second

	// deleteBatchSize is how many conversations or traces one transaction
	// deletes. Each delete cascades through many rows, and SQLite has one
	// writer, so a transaction is kept short.
	deleteBatchSize = 20

	drainBatchSize   = 16
	drainRetryAfter  = 2 * time.Minute
	drainMaxAttempts = 20

	// unusedAssetGrace is how long an asset may go with no resource held in it
	// before it is deleted. An asset is stored before the resource that holds
	// it is added, which a call resumed later can do well after.
	unusedAssetGrace = 24 * time.Hour

	// unusedAssetBatchSize is how many assets one transaction deletes. Most
	// assets are small images, and SQLite has one writer.
	unusedAssetBatchSize = 100
)

// DeleteConversation deletes a conversation with its requests, outputs,
// checkpoints and the rest of what it holds, and queues the removal of its
// workspace data. Its trace is kept.
func DeleteConversation(ctx context.Context, conversations convdb.ConversationQueries, pendingDeletes convdb.ConversationPendingDeleteQueries, id convdb.ConversationID) error {
	if err := pendingDeletes.EnqueueConversationPendingDelete(ctx, id.ExternalRepresentation()); err != nil {
		return err
	}
	return conversations.DeleteConversation(ctx, id)
}

// Worker deletes idle conversations and traces, removes the workspace data of
// deleted conversations, and deletes assets no resource is held in. A retention
// of zero keeps that kind forever.
type Worker struct {
	db             *tx.DB
	conversations  convdb.ConversationQueries
	pendingDeletes convdb.ConversationPendingDeleteQueries
	workspaceKV    convdb.WorkspaceKVQueries
	assets         convdb.AssetQueries
	traces         tracedb.TraceQueries
	snapshots      tracedb.TraceSnapshotQueries

	// fsBackend is nil on a server without a file store.
	fsBackend filestore.Backend

	conversationRetention time.Duration
	traceRetention        time.Duration
}

func NewWorker(db *tx.DB, fsBackend filestore.Backend, conversationRetention time.Duration, traceRetention time.Duration) *Worker {
	return &Worker{
		db:                    db,
		conversations:         convdb.NewConversationQueries(db),
		pendingDeletes:        convdb.NewConversationPendingDeleteQueries(db),
		workspaceKV:           convdb.NewWorkspaceKVQueries(db),
		assets:                convdb.NewAssetQueries(db),
		traces:                tracedb.NewTraceQueries(db),
		snapshots:             tracedb.NewTraceSnapshotQueries(db),
		fsBackend:             fsBackend,
		conversationRetention: conversationRetention,
		traceRetention:        traceRetention,
	}
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	first := time.NewTimer(startupSkew)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
	}

	ticker := time.NewTicker(interval)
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

// RunOnce does one pass: it deletes what has been idle too long, then removes
// what deleted conversations left behind.
func (w *Worker) RunOnce(ctx context.Context) {
	if w.conversationRetention > 0 {
		w.deleteIdleConversations(ctx, time.Now().Add(-w.conversationRetention))
	}
	w.drainPendingDeletes(ctx)
	w.deleteUnusedAssets(ctx, time.Now().Add(-unusedAssetGrace))
	if w.traceRetention > 0 {
		w.deleteIdleTraces(ctx, time.Now().Add(-w.traceRetention))
	}
}

func (w *Worker) deleteIdleConversations(ctx context.Context, idleSince time.Time) {
	for ctx.Err() == nil {
		// The conversations are found and deleted in one transaction, so a
		// request added after the search cannot be deleted with them.
		deleted, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (int, error) {
			idle, err := w.conversations.FindIdleConversations(ctx, idleSince, deleteBatchSize)
			if err != nil {
				return 0, err
			}
			for _, c := range idle {
				if err := DeleteConversation(ctx, w.conversations, w.pendingDeletes, c.ID); err != nil {
					return 0, err
				}
			}
			return len(idle), nil
		})
		if err != nil {
			log.Error(ctx, "retention: failed to delete idle conversations", "error", err)
			return
		}
		if deleted > 0 {
			log.Info(ctx, "retention: deleted idle conversations", "count", deleted)
		}
		if deleted < deleteBatchSize {
			return
		}
	}
}

func (w *Worker) deleteIdleTraces(ctx context.Context, idleSince time.Time) {
	for ctx.Err() == nil {
		deleted, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (int, error) {
			idle, err := w.traces.FindIdleTraces(ctx, idleSince, deleteBatchSize)
			if err != nil {
				return 0, err
			}
			for _, t := range idle {
				if err := w.traces.DeleteTrace(ctx, t.ID); err != nil {
					return 0, err
				}
			}
			return len(idle), nil
		})
		if err != nil {
			log.Error(ctx, "retention: failed to delete idle traces", "error", err)
			return
		}
		if deleted > 0 {
			log.Info(ctx, "retention: deleted idle traces", "count", deleted)
		}
		if deleted < deleteBatchSize {
			break
		}
	}

	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.snapshots.DeleteUnusedSnapshots(ctx)
	})
	if err != nil {
		log.Error(ctx, "retention: failed to delete unused trace snapshots", "error", err)
	}
}

func (w *Worker) deleteUnusedAssets(ctx context.Context, storedBefore time.Time) {
	for ctx.Err() == nil {
		deleted, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (int64, error) {
			result, err := w.assets.DeleteUnusedAssets(ctx, storedBefore, unusedAssetBatchSize)
			if err != nil {
				return 0, err
			}
			return result.RowsAffected()
		})
		if err != nil {
			log.Error(ctx, "retention: failed to delete unused assets", "error", err)
			return
		}
		if deleted > 0 {
			log.Info(ctx, "retention: deleted unused assets", "count", deleted)
		}
		if deleted < unusedAssetBatchSize {
			return
		}
	}
}

func (w *Worker) drainPendingDeletes(ctx context.Context) {
	rows, err := tx.DoTx(ctx, w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.ConversationPendingDelete, error) {
		return w.pendingDeletes.ClaimConversationPendingDeletes(ctx, time.Now().Add(-drainRetryAfter), drainMaxAttempts, drainBatchSize)
	})
	if err != nil {
		log.Error(ctx, "retention: failed to claim deleted conversations", "error", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if err := w.drain(ctx, row); err != nil {
			log.Error(ctx, "retention: failed to remove the workspace data of a deleted conversation",
				"conversation_id", row.ConversationID, "attempts", row.Attempts+1, "error", err)
			w.markFailed(ctx, row.ID, err)
		}
	}
}

// drain removes the files first. Removing them again is harmless, so if the
// transaction after fails, the next attempt repeats both.
func (w *Worker) drain(ctx context.Context, row *convdb.ConversationPendingDelete) error {
	if w.fsBackend != nil {
		if err := w.fsBackend.RemoveConversation(ctx, row.ConversationID); err != nil {
			return err
		}
	}
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		if err := w.workspaceKV.DeleteByNamespacePattern(ctx, workspace.ConversationKVPattern(row.ConversationID)); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, w.pendingDeletes.DeleteConversationPendingDelete(ctx, row.ID)
	})
	return err
}

func (w *Worker) markFailed(ctx context.Context, id convdb.ConversationPendingDeleteID, cause error) {
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.pendingDeletes.MarkConversationPendingDeleteFailed(ctx, id, cause.Error())
	})
	if err != nil {
		log.Error(ctx, "retention: failed to record a failed removal", "error", err)
	}
}
