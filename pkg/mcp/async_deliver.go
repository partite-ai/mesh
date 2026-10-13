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
	GetConversationMesh(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error)
}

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
			// The reply was not claimed, and is tried again after a delay.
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
		if err := w.Wait(ctx); err != nil {
			return
		}
	}
}

// errUndeliverable is a reply that names no run it could resume.
var errUndeliverable = errors.New("undeliverable")

// deliverOne claims one reply and resumes the run waiting for it. The resume
// commits before the claim, so a resume that fails leaves the reply to be
// claimed again; a claim that fails after the resume committed is delivered
// again and resumes nothing. In one database the two are one transaction.
// The run's database is locked before the queue's, as everywhere both are
// written. It reports false when there was no reply to claim.
func (h *AsyncDeliveryHandler) deliverOne(ctx context.Context) (bool, error) {
	ctx, commit, done, err := h.db.TransactionCtx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer done()
	ctx, commitClaim, doneClaim, err := h.queueDB.TransactionCtx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer doneClaim()

	resp, corr, ok, err := h.queueStore.ClaimAsyncResponse(ctx)
	if err != nil || !ok {
		return false, err
	}
	err = h.deliver(ctx, resp, corr)
	switch {
	case errors.Is(err, checkpoint.ErrNotDue):
		// The call already has a result, or its request ended: the reply is
		// consumed and resumes nothing.
		log.Info(ctx, "async response arrived for a call that is no longer waiting")
		err = nil
	case errors.Is(err, errUndeliverable):
		// Trying again cannot help, and would hold up the replies behind it.
		log.Error(ctx, "dropping an async response that cannot be delivered", "error", err)
		err = nil
	}
	if err != nil {
		return true, err
	}
	if err := commit(); err != nil {
		return true, err
	}
	return true, commitClaim()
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
