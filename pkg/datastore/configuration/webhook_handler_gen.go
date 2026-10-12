// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type WebhookHandlerCreateParams struct {
	WebhookDestinationID WebhookDestinationID
	Type                 WebhookHandlerType
	ArtifactID           WebhookHandlerArtifactID
	Config               map[string]string `modelg:"converter:json"`
}

type WebhookHandlerUpdateParams struct {
	WebhookDestinationID optional.Optional[WebhookDestinationID]
	Type                 optional.Optional[WebhookHandlerType]
	ArtifactID           optional.Optional[WebhookHandlerArtifactID]
	Config               optional.Optional[map[string]string] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"webhook_handler",
		"Webhook Handler",
		"",

		"artifact_id", "Artifact Id",

		"config", "Config",

		"created_at", "Created At",

		"id", "Id",

		"type", "Type",

		"updated_at", "Updated At",

		"webhook_destination_id", "Webhook Destination Id",
	)
}
