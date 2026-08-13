// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type ApiKeyCreateParams struct {
	Name        string
	Description optional.Optional[string]
	Kid         string   `modelg:"immutable"`
	SecretHash  []byte   `modelg:"immutable"`
	Scopes      []string `modelg:"converter:json"`
}

type ApiKeyUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	Scopes      optional.Optional[[]string] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"api_key",
		"Api Key",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"kid", "Kid",

		"name", "Name",

		"scopes", "Scopes",

		"secret_hash", "Secret Hash",

		"updated_at", "Updated At",
	)
}
