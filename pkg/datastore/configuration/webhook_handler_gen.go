// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type WebhookHandlerCreateParams struct {
	WebhookDestinationID WebhookDestinationID
	Type                 WebhookHandlerType
	Config               map[string]string `modelg:"converter:json"`
	Code                 []byte
}

type WebhookHandlerUpdateParams struct {
	WebhookDestinationID optional.Optional[WebhookDestinationID]
	Type                 optional.Optional[WebhookHandlerType]
	Config               optional.Optional[map[string]string] `modelg:"converter:json"`
	Code                 optional.Optional[[]byte]
}

func init() {
	registerModelTableInfo(
		"webhook_handler",
		"Webhook Handler",
		"",

		"code", "Code",

		"config", "Config",

		"created_at", "Created At",

		"id", "Id",

		"type", "Type",

		"updated_at", "Updated At",

		"webhook_destination_id", "Webhook Destination Id",
	)
}
