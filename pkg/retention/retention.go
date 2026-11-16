// Package retention deletes conversations and traces that have not been used
// for longer than they are kept, deletes assets no resource names any more or
// none named within a day of being stored, and removes the workspace data
// deleted conversations leave behind.
package retention

import (
	"context"
	"slices"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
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

	// unlinkedAssetBatchSize is how many assets, and their blobs, are deleted
	// together. SQLite has one writer.
	unlinkedAssetBatchSize = 100
)

// Worker deletes idle conversations and traces, and deletes the assets no
// resource names once they are due to be reclaimed, with their blobs. A
// retention of zero keeps that kind forever. A ConversationCleanup removes the workspace data of the
// conversations it deletes.
type Worker struct {
	db            *tx.DB
	conversations convdb.ConversationQueries
	// store deletes conversations, ending their active requests first.
	store     *convruntime.ConversationStore
	assets    convdb.AssetQueries
	blobs     asset.BlobStore
	traces    tracedb.TraceQueries
	snapshots tracedb.TraceSnapshotQueries

	conversationRetention time.Duration
	traceRetention        time.Duration
}

func NewWorker(db *tx.DB, store *convruntime.ConversationStore, blobs asset.BlobStore, conversationRetention time.Duration, traceRetention time.Duration) *Worker {
	return &Worker{
		db:                    db,
		conversations:         convdb.NewConversationQueries(db),
		store:                 store,
		assets:                convdb.NewAssetQueries(db),
		blobs:                 blobs,
		traces:                tracedb.NewTraceQueries(db),
		snapshots:             tracedb.NewTraceSnapshotQueries(db),
		conversationRetention: conversationRetention,
		traceRetention:        traceRetention,
	}
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	runEvery(ctx, w.RunOnce)
}

// runEvery runs pass once a minute, after a few seconds' wait, until ctx is
// cancelled.
func runEvery(ctx context.Context, pass func(context.Context)) {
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
		pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce does one pass.
func (w *Worker) RunOnce(ctx context.Context) {
	if w.conversationRetention > 0 {
		w.deleteIdleConversations(ctx, time.Now().Add(-w.conversationRetention))
	}
	w.deleteUnlinkedAssets(ctx, time.Now())
	if w.traceRetention > 0 {
		w.deleteIdleTraces(ctx, time.Now().Add(-w.traceRetention))
	}
}

func (w *Worker) deleteIdleConversations(ctx context.Context, idleSince time.Time) {
	for ctx.Err() == nil {
		// The store deletes the batch, so the end of each request still
		// active in it is reported.
		deleted, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (int, error) {
			idle, err := w.conversations.FindIdleConversationIDs(ctx, idleSince, deleteBatchSize)
			if err != nil {
				return 0, err
			}
			removed, err := w.store.Delete(ctx, idle)
			return len(removed), err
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
		deleted, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (int64, error) {
			result, err := w.traces.DeleteIdleTraces(ctx, idleSince, deleteBatchSize)
			if err != nil {
				return 0, err
			}
			return result.RowsAffected()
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

// deleteUnlinkedAssets deletes the assets due to be reclaimed by now. Their
// blobs are deleted first, and then the assets whose blobs are gone, so no
// write transaction waits on the blob store. An asset whose blob isn't
// deleted is kept and tried again next pass. An asset whose blob is gone stays
// due, and no resource may name it, so if deleting it fails it is deleted
// next pass.
func (w *Worker) deleteUnlinkedAssets(ctx context.Context, now time.Time) {
	for ctx.Err() == nil {
		due, err := tx.DoTx(ctx, w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.AssetDueToBeReclaimed, error) {
			return w.assets.FindAssetsDueToBeReclaimed(ctx, now, unlinkedAssetBatchSize)
		})
		if err != nil {
			log.Error(ctx, "retention: failed to find unlinked assets", "error", err)
			return
		}
		var blobKeys []string
		for _, a := range due {
			if a.BlobKey.HasValue() {
				blobKeys = append(blobKeys, a.BlobKey.Value())
			}
		}
		var undeletedBlobKeys []string
		if len(blobKeys) > 0 {
			undeletedBlobKeys, err = w.blobs.DeleteBlobs(ctx, blobKeys)
			if err != nil {
				log.Error(ctx, "retention: failed to delete the blobs of unlinked assets", "count", len(undeletedBlobKeys), "error", err)
			}
		}
		var reclaimed []convdb.AssetID
		for _, a := range due {
			if !a.BlobKey.HasValue() || !slices.Contains(undeletedBlobKeys, a.BlobKey.Value()) {
				reclaimed = append(reclaimed, a.ID)
			}
		}
		if len(reclaimed) > 0 {
			_, err = tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, w.assets.DeleteUnlinkedAssets(ctx, reclaimed)
			})
			if err != nil {
				log.Error(ctx, "retention: failed to delete unlinked assets", "error", err)
				return
			}
			log.Info(ctx, "retention: deleted unlinked assets", "count", len(reclaimed))
		}
		// The assets whose blobs weren't deleted would be found first again,
		// so the rest wait for the next pass.
		if len(undeletedBlobKeys) > 0 || len(due) < unlinkedAssetBatchSize {
			return
		}
	}
}

// A ConversationCleanup removes the workspace data of deleted conversations:
// the values and files of every conversation-scoped workspace in them.
type ConversationCleanup struct {
	db             *tx.DB
	pendingDeletes convdb.ConversationPendingDeleteQueries
	workspaceKV    convdb.WorkspaceKVQueries
	// fsBackend is nil on a server without a file store.
	fsBackend filestore.Backend
}

func NewConversationCleanup(db *tx.DB, fsBackend filestore.Backend) *ConversationCleanup {
	return &ConversationCleanup{
		db:             db,
		pendingDeletes: convdb.NewConversationPendingDeleteQueries(db),
		workspaceKV:    convdb.NewWorkspaceKVQueries(db),
		fsBackend:      fsBackend,
	}
}

// Run blocks until ctx is cancelled.
func (w *ConversationCleanup) Run(ctx context.Context) {
	runEvery(ctx, w.RunOnce)
}

// RunOnce removes what the conversations deleted so far left behind, a batch
// at a time until a batch comes back short.
func (w *ConversationCleanup) RunOnce(ctx context.Context) {
	for {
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
			drainErr := w.drain(ctx, row)
			if drainErr == nil {
				continue
			}
			log.Error(ctx, "retention: failed to remove the workspace data of a deleted conversation",
				"conversation_id", row.ConversationID, "attempts", row.Attempts+1, "error", drainErr)
			// A failure that isn't recorded would be claimed again at once, so
			// the pass stops.
			if _, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, w.pendingDeletes.MarkConversationPendingDeleteFailed(ctx, row.ID, drainErr.Error())
			}); err != nil {
				log.Error(ctx, "retention: failed to record a failed removal", "error", err)
				return
			}
		}
		if len(rows) < drainBatchSize {
			return
		}
	}
}

// drain removes the files first. Removing them again is harmless, so if the
// transaction after fails, the next attempt repeats both.
func (w *ConversationCleanup) drain(ctx context.Context, row *convdb.ConversationPendingDelete) error {
	if w.fsBackend != nil {
		if err := w.fsBackend.RemoveNamespace(ctx, workspace.ConversationFilesNamespace(row.ConversationID.ExternalRepresentation())); err != nil {
			return err
		}
	}
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		if err := w.workspaceKV.DeleteByConversationID(ctx, row.ConversationID.ExternalRepresentation()); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, w.pendingDeletes.DeleteConversationPendingDelete(ctx, row.ID)
	})
	return err
}
