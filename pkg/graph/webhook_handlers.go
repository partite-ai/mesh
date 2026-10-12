package graph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

func webhookHandlerTypeFromGraphQL(handlerType model.WebhookHandlerType) (configuration.WebhookHandlerType, error) {
	switch handlerType {
	case model.WebhookHandlerTypeJavascript:
		return configuration.WebhookHandlerTypeJavaScript, nil
	case model.WebhookHandlerTypeWasmComponent:
		return configuration.WebhookHandlerTypeWasmComponent, nil
	default:
		return "", fmt.Errorf("unsupported webhook handler type: %s", handlerType)
	}
}

func webhookHandlerTypeToGraphQL(handlerType configuration.WebhookHandlerType) (model.WebhookHandlerType, error) {
	switch handlerType {
	case configuration.WebhookHandlerTypeJavaScript:
		return model.WebhookHandlerTypeJavascript, nil
	case configuration.WebhookHandlerTypeWasmComponent:
		return model.WebhookHandlerTypeWasmComponent, nil
	default:
		return "", fmt.Errorf("unknown webhook handler type: %s", handlerType)
	}
}

// webhookHandlerConfigFromGraphQL converts the JSON config input to a map
// of strings. A nil input gives an empty map.
func webhookHandlerConfigFromGraphQL(config any) (map[string]string, error) {
	if config == nil {
		return map[string]string{}, nil
	}
	inConfig, ok := config.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("webhook handler config must be a map of string to string")
	}
	handlerConfig := make(map[string]string, len(inConfig))
	for k, v := range inConfig {
		strVal, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("webhook handler config values must be strings")
		}
		handlerConfig[k] = strVal
	}
	return handlerConfig, nil
}

// createWebhookHandlerArtifact reads uploaded handler code, checks that it
// runs as handlerType, and stores it.
func (r *Resolver) createWebhookHandlerArtifact(ctx context.Context, handlerType configuration.WebhookHandlerType, code *graphql.Upload) (configuration.WebhookHandlerArtifactID, error) {
	var zeroID configuration.WebhookHandlerArtifactID
	maxSize := webhook.MaxCodeSizeBytes(handlerType)
	if code.Size > int64(maxSize) {
		return zeroID, fmt.Errorf("webhook handler code size exceeds maximum allowed size of %d bytes", maxSize)
	}
	codeBytes, err := io.ReadAll(io.LimitReader(code.File, int64(maxSize)+1))
	if err != nil {
		log.Error(ctx, "failed to read webhook handler code", "error", err)
		return zeroID, fmt.Errorf("failed to read webhook handler code: %w", err)
	}
	if len(codeBytes) > maxSize {
		return zeroID, fmt.Errorf("webhook handler code size exceeds maximum allowed size of %d bytes", maxSize)
	}

	if err := r.webhookRuntime.ValidateHandlerCode(ctx, handlerType, codeBytes); err != nil {
		return zeroID, fmt.Errorf("invalid webhook handler code: %w", err)
	}

	artifact, err := r.webhookHandlerArtifactQueries.CreateWebhookHandlerArtifact(ctx, &configuration.WebhookHandlerArtifactCreateParams{
		ArtifactBytes:  codeBytes,
		ArtifactSHA256: webhook.CodeSHA256(codeBytes),
	})
	if err != nil {
		log.Error(ctx, "failed to store webhook handler code", "error", err)
		return zeroID, err
	}
	return artifact.ID, nil
}

// deleteWebhookDestination deletes a destination and its handler's code. The
// handler row goes with the destination, but its artifact has to be deleted
// here.
func (r *Resolver) deleteWebhookDestination(ctx context.Context, destinationID configuration.WebhookDestinationID) error {
	handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, destinationID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		handler = nil
	}
	if err := r.webhookDestinationQueries.DeleteWebhookDestination(ctx, destinationID); err != nil {
		return err
	}
	if handler == nil {
		return nil
	}
	return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, handler.ArtifactID)
}

func (r *Resolver) createWebhookHandler(ctx context.Context, destinationID configuration.WebhookDestinationID, input *model.WebhookHandlerCreateInput) error {
	handlerType, err := webhookHandlerTypeFromGraphQL(input.Type)
	if err != nil {
		return err
	}
	handlerConfig, err := webhookHandlerConfigFromGraphQL(input.Config.Value())
	if err != nil {
		return err
	}
	artifactID, err := r.createWebhookHandlerArtifact(ctx, handlerType, &input.Code)
	if err != nil {
		return err
	}
	err = r.webhookHandlerQueries.CreateWebhookHandler(ctx, &configuration.WebhookHandlerCreateParams{
		WebhookDestinationID: destinationID,
		Type:                 handlerType,
		ArtifactID:           artifactID,
		Config:               handlerConfig,
	})
	if err != nil {
		log.Error(ctx, "failed to create webhook handler", "webhookDestinationID", destinationID, "error", err)
		return err
	}
	return nil
}

// updateWebhookHandler applies input to the destination's handler. A nil
// input removes the handler.
func (r *Resolver) updateWebhookHandler(ctx context.Context, destinationID configuration.WebhookDestinationID, input *model.WebhookHandlerUpdateInput) error {
	oldHandler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, destinationID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Error(ctx, "failed to get existing webhook handler", "webhookDestinationID", destinationID, "error", err)
			return err
		}
		oldHandler = nil
	}

	if input == nil {
		if oldHandler == nil {
			return nil
		}
		if err := r.webhookHandlerQueries.DeleteWebhookHandlerByDestinationID(ctx, destinationID); err != nil {
			log.Error(ctx, "failed to delete webhook handler", "webhookDestinationID", destinationID, "error", err)
			return err
		}
		return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, oldHandler.ArtifactID)
	}

	var code *graphql.Upload
	if input.Code.IsSet() {
		code = input.Code.Value()
	}

	if oldHandler == nil {
		if !input.Type.IsSet() || input.Type.Value() == nil {
			return fmt.Errorf("webhook handler type is required when creating a new handler")
		}
		if code == nil {
			return fmt.Errorf("webhook handler code is required when creating a new handler")
		}
		return r.createWebhookHandler(ctx, destinationID, &model.WebhookHandlerCreateInput{
			Type:   *input.Type.Value(),
			Code:   *code,
			Config: input.Config,
		})
	}

	handlerType := oldHandler.Type
	if input.Type.IsSet() {
		if input.Type.Value() == nil {
			return fmt.Errorf("webhook handler type cannot be null")
		}
		handlerType, err = webhookHandlerTypeFromGraphQL(*input.Type.Value())
		if err != nil {
			return err
		}
	}
	if handlerType != oldHandler.Type && code == nil {
		return fmt.Errorf("webhook handler code is required when the handler type changes")
	}

	var handlerConfig optional.Optional[map[string]string]
	if input.Config.IsSet() {
		c, err := webhookHandlerConfigFromGraphQL(input.Config.Value())
		if err != nil {
			return err
		}
		handlerConfig = optional.Of(c)
	}

	var artifactID optional.Optional[configuration.WebhookHandlerArtifactID]
	if code != nil {
		id, err := r.createWebhookHandlerArtifact(ctx, handlerType, code)
		if err != nil {
			return err
		}
		artifactID = optional.Of(id)
	}

	err = r.webhookHandlerQueries.UpdateWebhookHandlerByDestinationID(ctx, destinationID, &configuration.WebhookHandlerUpdateParams{
		Type:       optional.Of(handlerType),
		ArtifactID: artifactID,
		Config:     handlerConfig,
	})
	if err != nil {
		log.Error(ctx, "failed to update webhook handler", "webhookDestinationID", destinationID, "error", err)
		return err
	}

	if artifactID.HasValue() {
		return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, oldHandler.ArtifactID)
	}
	return nil
}
