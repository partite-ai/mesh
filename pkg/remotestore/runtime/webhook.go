package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/artifactcache"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

type WebhookDestinationResolver struct {
	rsc            *remoteStoreClient
	db             *tx.DB
	artifacts      *artifactcache.Cache
	credentials    credential.Service
	webhookRuntime *webhook.Runtime
	webhookLimiter webhook.Limiter
}

// NewWebhookDestinationResolver returns a resolver that reads webhook
// destinations from the cloud. A webhook's conversation and request are
// written to db, the mesh's own database. Handler code is fetched into the
// artifact cache. Handler secrets are read through credentials.
func NewWebhookDestinationResolver(
	serverURL *url.URL,
	apiToken string,
	configCache *ConfigCache,
	db *tx.DB,
	artifacts *artifactcache.Cache,
	credentials credential.Service,
	webhookRuntime *webhook.Runtime,
	webhookLimiter webhook.Limiter,
) *WebhookDestinationResolver {
	return &WebhookDestinationResolver{
		rsc: &remoteStoreClient{
			baseURL:  serverURL,
			apiToken: apiToken,
			cache:    configCache,
		},
		db:             db,
		artifacts:      artifacts,
		credentials:    credentials,
		webhookRuntime: webhookRuntime,
		webhookLimiter: webhookLimiter,
	}
}

func (r *WebhookDestinationResolver) ResolveWebhookDestination(ctx context.Context, id string) (rest.WebhookDestinationExecutor, webhook.RequestHandler, error) {
	var webhookInfo remotestore.WebhookInfo
	err := r.rsc.Get(ctx, requestInfo{
		Path:   "/webhookdestinations/" + url.PathEscape(id),
		Target: &webhookInfo,
	})

	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil, nil, fmt.Errorf("webhook destination %s not found: %w", id, sql.ErrNoRows)
	}
	if err != nil {
		return nil, nil, err
	}

	var handler webhook.RequestHandler
	if webhookInfo.HandlerArtifactID != "" {
		codePath := fmt.Sprintf("/webhook_handler_artifacts/%s/bytes", url.PathEscape(webhookInfo.HandlerArtifactID))
		secrets, err := webhook.ReadSecrets(ctx, r.credentials, webhookInfo.DestinationID)
		if err != nil {
			return nil, nil, fmt.Errorf("read webhook handler secrets: %w", err)
		}
		handler = r.webhookRuntime.NewRequestHandler(&webhook.HandlerCode{
			Type:       configuration.WebhookHandlerType(webhookInfo.HandlerType),
			CodeSHA256: webhookInfo.HandlerArtifactSHA256,
			OpenCode: func(ctx context.Context) (io.ReadCloser, error) {
				file, err := r.artifacts.Open(ctx, webhookInfo.HandlerArtifactSHA256, func(ctx context.Context) (io.ReadCloser, error) {
					return r.rsc.Download(ctx, requestInfo{Path: codePath})
				})
				if err != nil {
					return nil, fmt.Errorf("fetch webhook handler code: %w", err)
				}
				return file, nil
			},
			Config:  webhookInfo.HandlerConfig,
			Secrets: secrets,
		}, r.webhookLimiter, func(ctx context.Context, call *configuration.WebhookHandlerCallCreateParams) {
			// The destination's owner reads its calls from the cloud, which
			// doesn't have this mesh's, so the call is logged here instead.
			log.LogAttrs(ctx, slog.LevelInfo, "webhook handler call",
				slog.String("webhookDestinationID", webhookInfo.DestinationID),
				slog.String("outcome", string(call.Outcome)),
				slog.Int("status", call.Status),
				slog.String("message", call.Message),
				slog.String("error", call.Error),
				slog.String("output", call.Output),
				slog.Int64("durationMs", call.DurationMs),
				slog.String("conversationID", call.ConversationID.Value()),
				slog.Group("request",
					slog.String("method", call.RequestMethod),
					slog.String("headers", call.RequestHeaders),
					slog.String("body", strings.ToValidUTF8(string(call.RequestBody), "\uFFFD")),
					slog.Int64("bodySize", call.RequestBodySize),
				),
			)
		})
	} else {
		handler = webhook.NewSimpleRequestHandler(webhook.WebhookHandlerMaxBodySizeBytes)
	}

	return func(ctx context.Context, f func(ctx context.Context, meshID optional.Optional[mesh.ID], meshVersionLabel optional.Optional[string], inputName string, routeID optional.Optional[mesh.RouteID]) (conversation.RequestID, error)) (conversation.RequestID, error) {
		ctx, commit, done, err := r.db.TransactionCtx(ctx, nil)
		if err != nil {
			return "", fmt.Errorf("failed to start transaction: %w", err)
		}
		defer done()

		route := optional.Nil[mesh.RouteID]()
		if webhookInfo.RouteID.HasValue() {
			route = optional.Of(mesh.RouteID(webhookInfo.RouteID.Value()))
		}

		requestID, err := f(ctx, optional.Of(mesh.ID(webhookInfo.MeshID)), webhookInfo.MeshVersionLabel, webhookInfo.InputName, route)
		if err != nil {
			return "", fmt.Errorf("failed to execute webhook function: %w", err)
		}
		if err := commit(); err != nil {
			return "", fmt.Errorf("failed to commit transaction: %w", err)
		}
		return requestID, nil
	}, handler, nil
}
