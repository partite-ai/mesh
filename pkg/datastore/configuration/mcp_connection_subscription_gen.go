// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type McpConnectionSubscriptionCreateParams struct {
	ConnectionID McpConnectionID `modelg:"immutable"`
	Name         string
	Criteria     []McpConnectionSubscriptionCriterion `modelg:"converter:json"`
}

type McpConnectionSubscriptionUpdateParams struct {
	Name     optional.Optional[string]
	Criteria optional.Optional[[]McpConnectionSubscriptionCriterion] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"mcp_connection_subscription",
		"Mcp Connection Subscription",
		"",

		"connection_id", "Connection Id",

		"created_at", "Created At",

		"criteria", "Criteria",

		"id", "Id",

		"name", "Name",

		"updated_at", "Updated At",
	)
}
