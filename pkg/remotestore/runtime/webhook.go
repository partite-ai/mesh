package runtime

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

type WebhookDestinationResolver struct {
	rsc *remoteStoreClient
}

func NewWebhookDestinationResolver(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
) *WebhookDestinationResolver {
	return &WebhookDestinationResolver{
		rsc: &remoteStoreClient{
			baseURL:      serverURL,
			apiKeyID:     apiKeyID,
			apiKeySecret: apiKeySecret,
		},
	}
}

func (r *WebhookDestinationResolver) ResolveWebhookDestination(ctx context.Context, id string) (rest.WebhookDestinationExecutor, webhook.RequestHandler, error) {
	var webhookInfo remotestore.WebhookInfo
	err := r.rsc.Get(ctx, requestInfo{
		Path:   "/webhookdestinations/" + url.PathEscape(id),
		Target: &webhookInfo,
	})

	if err != nil {
		return nil, nil, err
	}

	var handler webhook.RequestHandler
	if len(webhookInfo.HandlerCode) != 0 && webhookInfo.HandlerType != "" {
		switch webhookInfo.HandlerType {
		case string(configuration.WebhookHandlerTypeExtism):
			handler = webhook.NewExtismRequestHandler(webhookInfo.HandlerCode, webhookInfo.HandlerConfig, webhook.WebhookHandlerMaxBodySizeBytes)
		default:
			return nil, nil, fmt.Errorf("unsupported webhook handler type: %s", webhookInfo.HandlerType)
		}
	} else {
		handler = webhook.NewSimpleRequestHandler(webhook.WebhookHandlerMaxBodySizeBytes)
	}

	return func(ctx context.Context, f func(ctx context.Context, meshID optional.Optional[mesh.ID], meshVersionLabel optional.Optional[string], inputName string, routeID optional.Optional[mesh.RouteID]) (conversation.RequestID, error)) (conversation.RequestID, error) {
		route := optional.Nil[mesh.RouteID]()
		if webhookInfo.RouteID.HasValue() {
			route = optional.Of(mesh.RouteID(webhookInfo.RouteID.Value()))
		}

		return f(ctx, optional.Of(mesh.ID(webhookInfo.MeshID)), webhookInfo.MeshVersionLabel, webhookInfo.InputName, route)
	}, handler, nil
}
