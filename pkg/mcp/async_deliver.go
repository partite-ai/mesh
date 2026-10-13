package mcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConversationMeshProvider interface {
	// GetConversationMesh returns a conversation and the mesh version it runs.
	// It reports an error wrapping ErrConversationGone when either no longer
	// exists.
	GetConversationMesh(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error)
}

// ErrConversationGone is a conversation, or the mesh version it runs, that no
// longer exists.
var ErrConversationGone = errors.New("the conversation or its mesh version no longer exists")

type AsyncDeliveryHandler struct {
	db           *tx.DB
	queueDB      *tx.DB
	queueStore   QueueRequestStore
	meshProvider ConversationMeshProvider
	gateway      *Gateway
	done         chan struct{}
}

// NewAsyncDeliveryHandler delivers the replies queued in queueDB to the runs
// stored in db. The two may be one database.
func NewAsyncDeliveryHandler(
	db *tx.DB,
	queueDB *tx.DB,
	queueStore QueueRequestStore,
	meshProvider ConversationMeshProvider,
	gateway *Gateway,
) *AsyncDeliveryHandler {
	h := &AsyncDeliveryHandler{
		db:           db,
		queueDB:      queueDB,
		queueStore:   queueStore,
		meshProvider: meshProvider,
		gateway:      gateway,
		done:         make(chan struct{}),
	}

	go h.poll()
	return h
}

func (h *AsyncDeliveryHandler) Close() {
	close(h.done)
}

func (h *AsyncDeliveryHandler) poll() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-h.done
		cancel()
	}()
	w := h.queueStore.WatchAsyncResponses()
	defer w.Close()
	var delay time.Duration
	for {
		delivered, err := h.deliverOne(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			// The queue could not be read or written: nothing was claimed.
			delay = min(max(2*delay, time.Second), time.Minute)
			log.Error(ctx, "failed to deliver async response", "error", err, "retryIn", delay)
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			continue
		}
		delay = 0
		if delivered {
			continue
		}
		if err := h.waitForReply(ctx, w); err != nil {
			return
		}
	}
}

// waitForReply waits for a new reply, or for the earliest put-off one to be
// due. It returns an error only when ctx ends.
func (h *AsyncDeliveryHandler) waitForReply(ctx context.Context, w ResponseWatcher) error {
	var next time.Time
	var putOff bool
	_, err := tx.DoTx(ctx, h.queueDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (struct{}, error) {
		var err error
		next, putOff, err = h.queueStore.NextAsyncResponseRetry(ctx)
		return struct{}{}, err
	})
	if err != nil {
		log.Error(ctx, "failed to read when the next async response is due", "error", err)
		next, putOff = time.Now().Add(time.Minute), true
	}
	waitCtx := ctx
	if putOff {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithDeadline(ctx, next)
		defer cancel()
	}
	_ = w.Wait(waitCtx)
	return ctx.Err()
}

// errUndeliverable is a reply that names no run it could resume.
var errUndeliverable = errors.New("undeliverable")

// deliverOne claims the oldest reply that is due and resumes the run waiting
// for it. A reply whose resume fails is put off, so the replies behind it go
// on. It reports false when no reply was due.
func (h *AsyncDeliveryHandler) deliverOne(ctx context.Context) (bool, error) {
	reply, err := h.resumeOne(ctx)
	if reply == nil || err == nil {
		return reply != nil, err
	}
	retryIn := replyRetryDelay(reply.Attempts)
	log.Error(ctx, "failed to resume a run with an async response", "error", err, "attempts", reply.Attempts+1, "retryIn", retryIn)
	_, err = tx.DoTx(ctx, h.queueDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, h.queueStore.RetryAsyncResponse(ctx, reply.ID, time.Now().Add(retryIn))
	})
	return true, err
}

// replyRetryDelay is how long a reply that has failed to resume attempts times
// before waits to be tried again.
func replyRetryDelay(attempts int) time.Duration {
	return time.Second << min(attempts, 6) // 1s, doubling, capped at 64s
}

// resumeOne claims the oldest reply that is due and resumes the run waiting
// for it. The resume commits before the claim, so a resume that fails leaves
// the reply to be claimed again; a claim that fails after the resume committed
// is delivered again and resumes nothing. In one database the two are one
// transaction. The run's database is locked before the queue's, as everywhere
// both are written. It returns nil when no reply was due, and the reply with
// the error when resuming it failed.
func (h *AsyncDeliveryHandler) resumeOne(ctx context.Context) (*AsyncResponse, error) {
	ctx, commit, done, err := h.db.TransactionCtx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer done()
	ctx, commitClaim, doneClaim, err := h.queueDB.TransactionCtx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer doneClaim()

	reply, ok, err := h.queueStore.ClaimAsyncResponse(ctx, time.Now())
	if err != nil || !ok {
		return nil, err
	}
	err = h.deliver(ctx, reply.Response, reply.CorrelationKey)
	switch {
	case errors.Is(err, checkpoint.ErrNotDue):
		// The call already has a result, or its request ended: the reply is
		// consumed and resumes nothing.
		log.Info(ctx, "async response arrived for a call that is no longer waiting")
		err = nil
	case errors.Is(err, errUndeliverable), errors.Is(err, ErrConversationGone):
		// Trying again cannot help.
		log.Error(ctx, "dropping an async response that cannot be delivered", "error", err)
		err = nil
	}
	if err != nil {
		return reply, err
	}
	if err := commit(); err != nil {
		return reply, err
	}
	return reply, commitClaim()
}

func (h *AsyncDeliveryHandler) deliver(ctx context.Context, resp *QueueRequest, corr serializable.Value) error {
	convID, ok := serializable.GetMapValue[string](corr, "conversation_id")
	if !ok {
		return fmt.Errorf("%w: async response missing conversation_id", errUndeliverable)
	}

	value, ok := serializable.GetMapValue[serializable.Value](corr, "token")
	if !ok {
		return fmt.Errorf("%w: async response missing token", errUndeliverable)
	}
	token, err := checkpoint.ResumeTokenFrom(value)
	if err != nil {
		return fmt.Errorf("%w: async response has an invalid token: %w", errUndeliverable, err)
	}

	conversation, meshInstance, err := h.meshProvider.GetConversationMesh(ctx, convID)
	if err != nil {
		return fmt.Errorf("failed to get conversation mesh: %w", err)
	}

	toolResponse, err := h.gateway.CreateQueuedReplyResponse(ctx, resp, corr)
	if err != nil {
		return fmt.Errorf("failed to create tool call response: %w", err)
	}

	err = meshInstance.Resume(ctx, conversation, token, toolResponse)
	if err != nil {
		return fmt.Errorf("failed to resume mesh instance: %w", err)
	}
	return nil
}
