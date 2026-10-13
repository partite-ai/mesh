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
	Tags                   McpQueueTags              `modelg:"immutable,converter:json"`
	RequiredTool           optional.Optional[string] `modelg:"immutable"`
	RequiredToolHash       optional.Optional[string] `modelg:"immutable"`
	RequiredCapability     optional.Optional[string] `modelg:"immutable"`
	ResponseCorrelationKey serializable.Value        `modelg:"immutable"`
	Response               *mcp.QueueRequest         `modelg:"converter:json"`
	ReceiptHandle          optional.Optional[string]
	RedeliverAt            optional.Optional[time.Time]
	ReplyAttempts          int
	ReplyRetryAt           optional.Optional[time.Time]
}

type McpQueueRequestUpdateParams struct {
	Response      optional.Optional[*mcp.QueueRequest] `modelg:"converter:json"`
	ReceiptHandle optional.Optional[string]
	RedeliverAt   optional.Optional[time.Time]
	ReplyAttempts optional.Optional[int]
	ReplyRetryAt  optional.Optional[time.Time]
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

		"receipt_handle", "Receipt Handle",

		"redeliver_at", "Redeliver At",

		"reply_attempts", "Reply Attempts",

		"reply_retry_at", "Reply Retry At",

		"request_id", "Request Id",

		"request_type", "Request Type",

		"required_capability", "Required Capability",

		"required_tool", "Required Tool",

		"required_tool_hash", "Required Tool Hash",

		"response", "Response",

		"response_correlation_key", "Response Correlation Key",

		"status", "Status",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
