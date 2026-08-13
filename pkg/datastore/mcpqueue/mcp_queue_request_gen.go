// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
	"time"
)

type McpQueueRequestCreateParams struct {
	RequestType            McpRequestType            `modelg:"immutable"`
	ConnectionID           string                    `modelg:"immutable"`
	RequestID              optional.Optional[string] `modelg:"immutable"`
	Status                 McpRequestStatus          `modelg:"immutable"`
	Message                *mcp.QueueRequest         `modelg:"immutable,converter:json"`
	ResponseCorrelationKey serializable.Value        `modelg:"immutable"`
	Response               *mcp.QueueRequest         `modelg:"converter:json"`
	RedeliverAt            optional.Optional[time.Time]
}

type McpQueueRequestUpdateParams struct {
	Response    optional.Optional[*mcp.QueueRequest] `modelg:"converter:json"`
	RedeliverAt optional.Optional[time.Time]
}

func init() {
	registerModelTableInfo(
		"mcp_queue_request",
		"Mcp Queue Request",
		"",

		"connection_id", "Connection Id",

		"created_at", "Created At",

		"id", "Id",

		"message", "Message",

		"redeliver_at", "Redeliver At",

		"request_id", "Request Id",

		"request_type", "Request Type",

		"response", "Response",

		"response_correlation_key", "Response Correlation Key",

		"status", "Status",

		"updated_at", "Updated At",
	)
}
