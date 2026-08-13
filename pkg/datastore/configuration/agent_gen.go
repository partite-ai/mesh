// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type AgentCreateParams struct {
	Name        string
	Description optional.Optional[string]
	Tags        []*common.Tag `modelg:"converter:json"`
}

type AgentUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	Tags        optional.Optional[[]*common.Tag] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"agent",
		"Agent",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
