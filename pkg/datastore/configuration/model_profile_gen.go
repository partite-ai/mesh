// Generated source. DO NOT EDIT
package configuration

import (
	"encoding/json"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type ModelProfileCreateParams struct {
	Name          string
	Description   optional.Optional[string]
	ProviderID    ModelProviderID `modelg:"immutable"`
	ProfileConfig json.RawMessage `modelg:"converter:json"`
	Tags          []*common.Tag   `modelg:"converter:json"`
}

type ModelProfileUpdateParams struct {
	Name          optional.Optional[string]
	Description   optional.Optional[string]
	ProfileConfig optional.Optional[json.RawMessage] `modelg:"converter:json"`
	Tags          optional.Optional[[]*common.Tag]   `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"model_profile",
		"Model Profile",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"profile_config", "Profile Config",

		"provider_config", "Provider Config",

		"provider_id", "Provider Id",

		"provider_name", "Provider Name",

		"provider_type", "Provider Type",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
