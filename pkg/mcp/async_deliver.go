package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ConversationMeshProvider interface {
	GetConversationMesh(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error)
}

type AsyncDeliveryHandler struct {
	db           *tx.DB
	queueStore   QueueRequestStore
	meshProvider ConversationMeshProvider
	gateway      *Gateway
	done         chan struct{}
}

func NewAsyncDeliveryHandler(
	db *tx.DB,
	queueStore QueueRequestStore,
	meshProvider ConversationMeshProvider,
	gateway *Gateway,
) *AsyncDeliveryHandler {
	h := &AsyncDeliveryHandler{
		db:           db,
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
	for {
		resp, corr, completeResponse, err := h.queueStore.TakeAsyncResponse(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Error(ctx, "failed to take async response", "error", err)
			continue
		}

		err = h.deliver(ctx, resp, corr)
		if err != nil {
			log.Error(ctx, "failed to deliver async response", "error", err)
			continue
		}
		completeResponse()
	}
}

func (h *AsyncDeliveryHandler) deliver(ctx context.Context, resp *QueueRequest, corr serializable.Value) error {
	var responseMessage JSONRPCResponse
	err := json.Unmarshal(resp.Message, &responseMessage)
	if err != nil {
		return err
	}

	convID, ok := serializable.GetMapValue[string](corr, "conversation_id")
	if !ok {
		return fmt.Errorf("async response missing conversation_id: %v", resp)
	}

	connectionID, ok := serializable.GetMapValue[string](corr, "connection_id")
	if !ok {
		return fmt.Errorf("async response missing connection_id: %v", resp)
	}

	token, ok := serializable.GetMapValue[serializable.Value](corr, "token")
	if !ok {
		return fmt.Errorf("async response missing token: %v", resp)
	}

	ctx, commit, done, err := h.db.TransactionCtx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer done()

	conversation, meshInstance, err := h.meshProvider.GetConversationMesh(ctx, convID)
	if err != nil {
		return fmt.Errorf("failed to get conversation mesh: %w", err)
	}

	toolResponse, err := h.gateway.CreateToolCallResponse(ctx, connectionID, responseMessage.Result)
	if err != nil {
		return fmt.Errorf("failed to create tool call response: %w", err)
	}

	err = meshInstance.Resume(ctx, conversation, token, toolResponse)
	if err != nil {
		return fmt.Errorf("failed to resume mesh instance: %w", err)
	}

	return commit()
}
