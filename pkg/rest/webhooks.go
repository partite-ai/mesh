package rest

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

type WebhookDestinationExecutor func(context.Context, func(ctx context.Context, meshID optional.Optional[mesh.ID], meshVersionLabel optional.Optional[string], inputName string, routeID optional.Optional[mesh.RouteID]) (conversation.RequestID, error)) (conversation.RequestID, error)

type WebhookDestinationResolver interface {
	ResolveWebhookDestination(ctx context.Context, externalID string) (WebhookDestinationExecutor, webhook.RequestHandler, error)
}

type WebhooksAPI struct {
	mux                        *http.ServeMux
	webhookDestinationResolver WebhookDestinationResolver
	meshProvider               MeshProvider
	convoStore                 *runtime.ConversationStore
}

func NewWebhooksAPI(
	webhookDestinationResolver WebhookDestinationResolver,
	meshProvider MeshProvider,
	convoStore *runtime.ConversationStore,
) *WebhooksAPI {
	api := &WebhooksAPI{
		mux:                        http.NewServeMux(),
		webhookDestinationResolver: webhookDestinationResolver,
		meshProvider:               meshProvider,
		convoStore:                 convoStore,
	}

	api.mux.HandleFunc("POST /webhooks/{id}", api.handleWebhookDestinationByID)

	return api
}

func (api *WebhooksAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	api.mux.ServeHTTP(w, r)
}

func (api *WebhooksAPI) handleWebhookDestinationByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()

	executor, handler, err := api.webhookDestinationResolver.ResolveWebhookDestination(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Warn(ctx, "Webhook destination not found", "externalID", id)
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		log.Error(ctx, "Failed to create webhook executor", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	handler.HandleRequest(w, r, func(body serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
		bodyM, ok := body.(serializable.VMap)
		if !ok {
			// The body is the sender's data, so it is not logged.
			var bodyType string
			switch body.(type) {
			case serializable.VList:
				bodyType = "array"
			case serializable.VString:
				bodyType = "string"
			case serializable.VInt, serializable.VFloat:
				bodyType = "number"
			case serializable.VBool:
				bodyType = "boolean"
			case nil:
				bodyType = "null"
			default:
				bodyType = fmt.Sprintf("%T", body)
			}
			log.LogAttrs(ctx, slog.LevelInfo, "webhook body is not a JSON object", slog.String("type", bodyType))
			return nil, "", errors.Enhanced(errors.New("invalid request body")).
				WithCategory(errors.ErrorCategoryValidation).
				WithUserMessage("the request body must be a JSON object")
		}

		var convo conversation.Conversation

		requestID, err := executor(ctx, func(ctx context.Context, meshID optional.Optional[mesh.ID], meshVersionLabel optional.Optional[string], inputName string, routeID optional.Optional[mesh.RouteID]) (conversation.RequestID, error) {
			graph, err := api.meshProvider.GetMesh(ctx, meshID, optional.Optional[int]{}, meshVersionLabel, routeID)
			if errors.Is(err, sql.ErrNoRows) {
				return "", errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound)
			}
			if err != nil {
				log.Error(ctx, "Failed to retrieve mesh", "error", err)
				return "", err
			}

			m, err := api.meshProvider.BuildMesh(graph)
			if err != nil {
				log.Error(ctx, "Failed to build mesh", "error", err)
				return "", err
			}

			convo, err = api.convoStore.NewConversation(ctx, graph.MeshID, graph.VersionID)
			if err != nil {
				log.LogAttrs(ctx, slog.LevelError, "error creating conversation", slog.Any("error", err))
				return "", err
			}
			trace.Start(ctx, convo.ID(), graph.BuildSnapshot())

			requestID, err := m.Request(ctx, convo, inputName, bodyM)
			if err != nil {
				log.LogAttrs(ctx, slog.LevelError, "error sending request to mesh", slog.Any("error", err))
				return "", err
			}
			return requestID, nil
		})

		return convo, requestID, err
	})
}
