// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type McpConnectionCreateParams struct {
	Name      string
	Transport McpConnectionTransport
}

type McpConnectionUpdateParams struct {
	Name      optional.Optional[string]
	Transport optional.Optional[McpConnectionTransport]
}

func init() {
	registerModelTableInfo(
		"mcp_connection",
		"Mcp Connection",
		"",

		"created_at", "Created At",

		"id", "Id",

		"name", "Name",

		"transport", "Transport",

		"updated_at", "Updated At",
	)
}
