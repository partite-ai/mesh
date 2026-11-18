package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/rest"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

// defaultDataDir returns the on-disk root where mesh keeps per-host state
// ($HOME/.partite). Mirrors the path getDefaultDBURL constructs but without
// URL encoding — used for raw filesystem paths (e.g. the particle blob
// cache).
func defaultDataDir(name string) (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	root := filepath.Join(homeDir, ".partite")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", root, err)
	}
	return filepath.Join(root, name), nil
}

func getDefaultDBURL(dbName string) (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	os.MkdirAll(filepath.Join(homeDir, ".partite"), 0755)
	absPath, err := filepath.Abs(filepath.Join(os.Getenv("HOME"), ".partite", dbName))
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path: %w", err)
	}
	parts := strings.Split(absPath, string(filepath.Separator))
	dbURL := "file:"
	for _, part := range parts {
		if part != "" {
			dbURL += "/" + url.PathEscape(part)
		}
	}
	return dbURL, nil
}

type conversationMeshProvider struct {
	meshProvider meshBuilder
	convStore    *convruntime.ConversationStore
}

func (p *conversationMeshProvider) GetConversationMesh(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error) {
	conv, err := p.convStore.Get(ctx, conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, fmt.Errorf("%w: conversation %s", mcp.ErrConversationGone, conversationID)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get conversation: %w", err)
	}

	meshVersion, err := p.meshProvider.GetConversationMesh(ctx, conv)
	if errors.Is(err, mesh.ErrVersionNotFound) {
		return nil, nil, fmt.Errorf("%w: %w", mcp.ErrConversationGone, err)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get mesh: %w", err)
	}

	return conv, meshVersion, nil
}

type apiKeyResolver struct {
	db      *tx.DB
	queries configuration.ApiKeyQueries
}

func (r *apiKeyResolver) GetAPIKeyExecutorByKid(ctx context.Context, kid string) (authz.APIKeyExecutor, error) {
	ctx, _, done, err := r.db.TransactionCtx(ctx, &tx.Opts{
		ReadOnly: true,
	})
	if err != nil {
		return nil, err
	}
	defer done()

	apiKey, err := r.queries.GetApiKeyByKid(ctx, kid)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, f func(ctx context.Context, hash []byte, scopes []authz.Scope)) {
		scopes := make([]authz.Scope, len(apiKey.Scopes))
		for i, scope := range apiKey.Scopes {
			scopes[i] = authz.Scope(scope)
		}
		f(ctx, apiKey.SecretHash, scopes)
	}, nil
}

type webhookDestinationResolver struct {
	db                 *tx.DB
	destinationQueries configuration.WebhookDestinationQueries
	handlerQueries     configuration.WebhookHandlerQueries
	artifactQueries    configuration.WebhookHandlerArtifactQueries
	callQueries        configuration.WebhookHandlerCallQueries
	blobs              *blob.Store[configuration.BlobID]
	credentials        credential.Service
	webhookRuntime     *webhook.Runtime
	webhookLimiter     webhook.Limiter
}

func (r *webhookDestinationResolver) ResolveWebhookDestination(ctx context.Context, externalID string) (rest.WebhookDestinationExecutor, webhook.RequestHandler, error) {
	txctx, _, done, err := r.db.TransactionCtx(ctx, &tx.Opts{
		ReadOnly: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer done()

	webhookDestination, err := r.destinationQueries.GetWebhookDestinationByExternalID(txctx, externalID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get webhook destination: %w", err)
	}

	var handler webhook.RequestHandler
	webhookHandler, err := r.handlerQueries.FindWebhookHandlerByDestinationID(txctx, webhookDestination.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			handler = webhook.NewSimpleRequestHandler(webhook.WebhookHandlerMaxBodySizeBytes)
		} else {
			return nil, nil, fmt.Errorf("failed to get webhook handler: %w", err)
		}
	} else {
		artifact, err := r.artifactQueries.GetWebhookHandlerArtifact(txctx, webhookHandler.ArtifactID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get webhook handler artifact: %w", err)
		}
		secrets, err := webhook.ReadSecrets(txctx, r.credentials, webhookDestination.ID.ExternalRepresentation())
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read webhook handler secrets: %w", err)
		}
		handler = r.webhookRuntime.NewRequestHandler(&webhook.HandlerCode{
			Type:       webhookHandler.Type,
			CodeSHA256: artifact.ArtifactSHA256,
			OpenCode: func(ctx context.Context) (io.ReadCloser, error) {
				handle, err := tx.DoTx(ctx, r.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*blob.Handle, error) {
					return r.blobs.OpenHandle(ctx, artifact.BlobID)
				})
				if err != nil {
					return nil, err
				}
				content, _, err := handle.Open(ctx)
				return content, err
			},
			Config:  webhookHandler.Config,
			Secrets: secrets,
		}, r.webhookLimiter, func(ctx context.Context, call *configuration.WebhookHandlerCallCreateParams) {
			call.WebhookDestinationID = webhookDestination.ID
			_, err := tx.DoTx(ctx, r.db, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, r.callQueries.CreateWebhookHandlerCall(ctx, call)
			})
			if err != nil {
				log.Error(ctx, "failed to record webhook handler call", "webhookDestinationID", webhookDestination.ID, "error", err)
			}
		})
	}

	return func(ctx context.Context, fn func(ctx context.Context, meshID optional.Optional[mesh.ID], meshVersionLabel optional.Optional[string], inputName string, routeID optional.Optional[mesh.RouteID]) (conversation.RequestID, error)) (conversation.RequestID, error) {
		ctx, commit, done, err := r.db.TransactionCtx(ctx, nil)
		if err != nil {
			return "", fmt.Errorf("failed to start transaction: %w", err)
		}
		defer done()

		route := optional.Nil[mesh.RouteID]()
		if webhookDestination.RouteID.HasValue() {
			route = optional.Of(mesh.RouteID(webhookDestination.RouteID.Value().ExternalRepresentation()))
		}

		requestID, err := fn(ctx, optional.Of(mesh.ID(webhookDestination.MeshID.ExternalRepresentation())), webhookDestination.MeshVersionLabel, webhookDestination.InputName, route)
		if err != nil {
			return "", fmt.Errorf("failed to execute webhook function: %w", err)
		}

		if err := commit(); err != nil {
			return "", fmt.Errorf("failed to commit transaction: %w", err)
		}

		return requestID, nil
	}, handler, nil
}
