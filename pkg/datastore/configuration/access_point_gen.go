// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type AccessPointCreateParams struct {
	Name                       string
	Description                optional.Optional[string]
	Tags                       []*common.Tag `modelg:"converter:json"`
	AuthorizationServerURL     optional.Optional[string]
	ClientTokenLifetimeSeconds int
}

type AccessPointUpdateParams struct {
	Name                       optional.Optional[string]
	Description                optional.Optional[string]
	Tags                       optional.Optional[[]*common.Tag] `modelg:"converter:json"`
	AuthorizationServerURL     optional.Optional[string]
	ClientTokenLifetimeSeconds optional.Optional[int]
}

func init() {
	registerModelTableInfo(
		"access_point",
		"Access Point",
		"",

		"authorization_server_url", "Authorization Server Url",

		"client_token_lifetime_seconds", "Client Token Lifetime Seconds",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
