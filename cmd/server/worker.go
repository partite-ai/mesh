package main

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
)

// maxWorkItemAttempts is how many times an item is taken before the worker
// gives up on it. An item that keeps failing to prepare or to commit fails the
// same way each time, so its request ends with an error rather than retrying
// forever. A model error is not one of these: it is recorded as a failed step,
// and the step is scheduled again as new work.
const maxWorkItemAttempts = 5

// An item that fails to prepare or to commit is tried again after a backoff
// that doubles from failedWorkItemBackoff, up to failedWorkItemBackoffCap.
const (
	failedWorkItemBackoff    = time.Second
	failedWorkItemBackoffCap = time.Minute
)

// workItemWorker runs the work scheduled in the work_item table. This process
// is the only one that runs it, so which items are being worked on is known
// here, in memory: one loop hands each due item to a worker goroutine, and
// skips the items that are in flight. Each item is prepared in a read-only
// transaction, performed with no transaction open, and committed in a write
// transaction that also deletes the item.
type workItemWorker struct {
	db            *tx.DB
	items         convdb.WorkItemQueries
	conversations *convruntime.ConversationStore
	meshes        mcp.ConversationMeshProvider
	notifier      changenotifier.ChangeNotifier
	workers       int
}

func newWorkItemWorker(db *tx.DB, items convdb.WorkItemQueries, conversations *convruntime.ConversationStore, meshes mcp.ConversationMeshProvider, notifier changenotifier.ChangeNotifier, workers int) *workItemWorker {
	if workers < 1 {
		workers = 1
	}
	return &workItemWorker{
		db:            db,
		items:         items,
		conversations: conversations,
		meshes:        meshes,
		notifier:      notifier,
		workers:       workers,
	}
}

// Run runs work until ctx is done. Items left by a process that stopped are
// run like any others.
func (w *workItemWorker) Run(ctx context.Context) {
	taken := make(chan *convdb.WorkItem)
	finished := make(chan convdb.WorkItemID, w.workers)
	var wg sync.WaitGroup
	for range w.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range taken {
				w.run(ctx, item)
				finished <- item.ID
			}
		}()
	}
	defer wg.Wait()
	defer close(taken)

	watcher := w.notifier.Watch(changenotifier.EventTypeInsert, "work_item")
	defer watcher.Close()

	inFlight := make(map[convdb.WorkItemID]bool)
	for ctx.Err() == nil {
	drain:
		for {
			select {
			case id := <-finished:
				delete(inFlight, id)
			default:
				break drain
			}
		}

		var delay time.Duration
		if len(inFlight) < w.workers {
			item, wait, err := w.take(ctx, inFlight)
			if err != nil {
				log.Error(ctx, "failed to take a work item", "error", err)
				wait = failedWorkItemBackoff
			}
			if item != nil {
				inFlight[item.ID] = true
				taken <- item
				continue
			}
			delay = wait
		}
		if id, ok := w.wait(ctx, watcher, finished, delay); ok {
			delete(inFlight, id)
		}
	}
}

// take takes the next item that is due and not in flight. When none is due, it
// returns how long until one is, or zero when there is none.
func (w *workItemWorker) take(ctx context.Context, inFlight map[convdb.WorkItemID]bool) (*convdb.WorkItem, time.Duration, error) {
	items, err := tx.DoTx(ctx, w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.WorkItem, error) {
		// One more than the items in flight holds the next item that isn't.
		return w.items.ListWorkItems(ctx, len(inFlight)+1)
	})
	if err != nil {
		return nil, 0, err
	}
	for _, item := range items {
		if inFlight[item.ID] {
			continue
		}
		if wait := time.Until(item.NotBefore); wait > 0 {
			return nil, wait, nil
		}
		taken, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (*convdb.WorkItem, error) {
			return w.items.TakeWorkItem(ctx, item.ID)
		})
		if errors.Is(err, sql.ErrNoRows) {
			// The item was deleted after it was listed: deleting its
			// conversation or its request deletes it. List the items again.
			return nil, time.Millisecond, nil
		}
		return taken, 0, err
	}
	return nil, 0, nil
}

// wait waits until a worker finishes an item, an item is inserted, or delay
// passes. A zero delay waits for the other two only. It reports the item that
// finished, if one did.
func (w *workItemWorker) wait(ctx context.Context, watcher changenotifier.Watcher, finished <-chan convdb.WorkItemID, delay time.Duration) (convdb.WorkItemID, bool) {
	waitCtx, cancel := context.WithCancel(ctx)
	if delay > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, delay)
	}
	inserted := make(chan struct{})
	go func() {
		defer close(inserted)
		_ = watcher.Wait(waitCtx)
	}()
	defer func() {
		cancel()
		<-inserted
	}()
	select {
	case id := <-finished:
		return id, true
	case <-inserted:
	case <-waitCtx.Done():
	}
	return 0, false
}

func (w *workItemWorker) run(ctx context.Context, item *convdb.WorkItem) {
	if item.Attempts > maxWorkItemAttempts {
		w.giveUp(ctx, item, errors.New("an internal error stopped this request"))
		return
	}

	token, err := checkpoint.ResumeTokenFrom(item.Token)
	if err != nil {
		log.Error(ctx, "dropping a work item with an invalid token", "error", err, "item", item.ID)
		w.delete(ctx, item)
		return
	}

	conversationID := item.ConversationID.ExternalRepresentation()
	work, err := tx.DoTx(ctx, w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (mesh.Work, error) {
		convo, m, err := w.meshes.GetConversationMesh(ctx, conversationID)
		if err != nil {
			return nil, err
		}
		return m.ResolveWork(ctx, convo, token)
	})
	if errors.Is(err, checkpoint.ErrNotDue) {
		w.delete(ctx, item)
		return
	}
	if err != nil {
		log.Error(ctx, "failed to prepare a work item", "error", err, "item", item.ID)
		w.delay(ctx, item)
		return
	}

	if err := work.Perform(ctx); err != nil {
		log.Info(ctx, "work item performed with an error", "error", err, "item", item.ID)
	}

	_, err = tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		if err := work.Commit(ctx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, w.items.DeleteWorkItem(ctx, item.ID)
	})
	switch {
	case errors.Is(err, checkpoint.ErrNotDue):
		// Other work committed first, or the request ended. Nothing this work
		// wrote is kept.
		w.delete(ctx, item)
	case errors.Is(err, perrors.ErrStorageFull):
		// Committing again would fail the same way, so the request ends with
		// the reason now.
		w.giveUp(ctx, item, err)
	case err != nil:
		log.Error(ctx, "failed to commit a work item", "error", err, "item", item.ID)
		w.delay(ctx, item)
	}
}

// delay schedules an item that failed to be tried again after a backoff.
func (w *workItemWorker) delay(ctx context.Context, item *convdb.WorkItem) {
	backoff := failedWorkItemBackoff
	for i := 1; i < item.Attempts && backoff < failedWorkItemBackoffCap; i++ {
		backoff *= 2
	}
	notBefore := time.Now().Add(min(backoff, failedWorkItemBackoffCap)).UTC()
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.items.DelayWorkItem(ctx, item.ID, notBefore)
	})
	if err != nil {
		log.Error(ctx, "failed to delay a work item", "error", err, "item", item.ID)
	}
}

// giveUp ends the request of an item that cannot be done with cause, and
// deletes the item.
func (w *workItemWorker) giveUp(ctx context.Context, item *convdb.WorkItem, cause error) {
	log.Error(ctx, "giving up on a work item", "item", item.ID, "attempts", item.Attempts, "cause", cause)
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		convo, err := w.conversations.Get(ctx, item.ConversationID.ExternalRepresentation())
		if errors.Is(err, sql.ErrNoRows) {
			// The conversation was deleted, and deleting it deleted the item.
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, err
		}
		requestID := conversation.RequestID(item.RequestID.ExternalRepresentation())
		err = convo.FailRequest(ctx, requestID, cause)
		if err != nil && !errors.Is(err, conversation.ErrRequestNotActive) {
			return struct{}{}, err
		}
		return struct{}{}, w.items.DeleteWorkItem(ctx, item.ID)
	})
	if err != nil {
		log.Error(ctx, "failed to give up on a work item", "error", err, "item", item.ID)
		w.delay(ctx, item)
	}
}

func (w *workItemWorker) delete(ctx context.Context, item *convdb.WorkItem) {
	_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.items.DeleteWorkItem(ctx, item.ID)
	})
	if err != nil {
		log.Error(ctx, "failed to delete a work item", "error", err, "item", item.ID)
	}
}
