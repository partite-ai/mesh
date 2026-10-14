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
	rsc            *remoteStoreClient
	cache          BlobCache
	webhookRuntime *webhook.Runtime
}

// NewWebhookDestinationResolver returns a resolver that reads webhook
// destinations from the cloud. Handler code is fetched through cache, which
// may be nil.
func NewWebhookDestinationResolver(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
	cache BlobCache,
	webhookRuntime *webhook.Runtime,
) *WebhookDestinationResolver {
	return &WebhookDestinationResolver{
		rsc: &remoteStoreClient{
			baseURL:      serverURL,
			apiKeyID:     apiKeyID,
			apiKeySecret: apiKeySecret,
		},
		cache:          cache,
		webhookRuntime: webhookRuntime,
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
	if webhookInfo.HandlerArtifactID != "" {
		code, err := fetchArtifactBytes(ctx, r.rsc, r.cache,
			fmt.Sprintf("/webhook_handler_artifacts/%s/bytes", url.PathEscape(webhookInfo.HandlerArtifactID)),
			webhookInfo.HandlerArtifactSHA256)
		if err != nil {
			return nil, nil, fmt.Errorf("fetch webhook handler code: %w", err)
		}
		handler = r.webhookRuntime.NewRequestHandler(&webhook.HandlerCode{
			Type:       configuration.WebhookHandlerType(webhookInfo.HandlerType),
			Code:       code,
			CodeSHA256: webhook.CodeSHA256(code),
			Config:     webhookInfo.HandlerConfig,
		})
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
