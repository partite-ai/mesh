// Generated source. DO NOT EDIT
package configuration

import (
	"encoding/json"
	"github.com/partite-ai/optional"
)

type EmbeddingProfileCreateParams struct {
	Name          string
	Description   optional.Optional[string]
	ProviderID    ModelProviderID `modelg:"immutable"`
	ProfileConfig json.RawMessage `modelg:"converter:json"`
	Dimensions    int
}

type EmbeddingProfileUpdateParams struct {
	Name          optional.Optional[string]
	Description   optional.Optional[string]
	ProfileConfig optional.Optional[json.RawMessage] `modelg:"converter:json"`
	Dimensions    optional.Optional[int]
}

func init() {
	registerModelTableInfo(
		"embedding_profile",
		"Embedding Profile",
		"",

		"created_at", "Created At",

		"description", "Description",

		"dimensions", "Dimensions",

		"id", "Id",

		"name", "Name",

		"profile_config", "Profile Config",

		"provider_config", "Provider Config",

		"provider_id", "Provider Id",

		"provider_name", "Provider Name",

		"provider_type", "Provider Type",

		"updated_at", "Updated At",
	)
}
