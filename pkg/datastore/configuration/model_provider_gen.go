// Generated source. DO NOT EDIT
package configuration

import (
	"encoding/json"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type ModelProviderCreateParams struct {
	Name           string
	Description    optional.Optional[string]
	ProviderType   ModelProviderType `modelg:"immutable"`
	ProviderConfig json.RawMessage   `modelg:"converter:json"`
	Tags           []*common.Tag     `modelg:"converter:json"`
}

type ModelProviderUpdateParams struct {
	Name           optional.Optional[string]
	Description    optional.Optional[string]
	ProviderConfig optional.Optional[json.RawMessage] `modelg:"converter:json"`
	Tags           optional.Optional[[]*common.Tag]   `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"model_provider",
		"Model Provider",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"provider_config", "Provider Config",

		"provider_type", "Provider Type",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
