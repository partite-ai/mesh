package configuration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
)

func (q *WebhookDestinationQueries) CreateWebhookDestination(
	ctx context.Context,
	params *WebhookDestinationCreateParams,
) (*WebhookDestination, error) {
	var externalID [32]byte
	rand.Read(externalID[:])
	externalIDStr := base64.RawURLEncoding.EncodeToString(externalID[:])

	return q.createWebhookDestination(ctx, &webhookDestinationInternalCreateParams{
		Name:             params.Name,
		Description:      params.Description,
		ExternalID:       externalIDStr,
		MeshID:           params.MeshID,
		MeshVersionLabel: params.MeshVersionLabel,
		InputName:        params.InputName,
	})
}
