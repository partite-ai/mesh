// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type WebhookHandlerCallCreateParams struct {
	WebhookDestinationID WebhookDestinationID
	Outcome              WebhookHandlerCallOutcome
	Status               int
	Message              string
	Error                string
	Output               string
	DurationMs           int64
	RequestMethod        string
	RequestHeaders       string
	RequestBody          []byte
	RequestBodySize      int64
	ConversationID       optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"webhook_handler_call",
		"Webhook Handler Call",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"duration_ms", "Duration Ms",

		"error", "Error",

		"id", "Id",

		"message", "Message",

		"outcome", "Outcome",

		"output", "Output",

		"request_body", "Request Body",

		"request_body_size", "Request Body Size",

		"request_headers", "Request Headers",

		"request_method", "Request Method",

		"status", "Status",

		"webhook_destination_id", "Webhook Destination Id",
	)
}
