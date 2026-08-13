// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/mcp"
)

type McpInboundRequestCreateParams struct {
	ConnectionID string            `modelg:"immutable"`
	SessionID    string            `modelg:"immutable"`
	Message      *mcp.QueueRequest `modelg:"immutable,converter:json"`
}

func init() {
	registerModelTableInfo(
		"mcp_inbound_request",
		"Mcp Inbound Request",
		"",

		"connection_id", "Connection Id",

		"created_at", "Created At",

		"id", "Id",

		"message", "Message",

		"session_id", "Session Id",
	)
}
