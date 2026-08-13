// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type ModelSetCreateParams struct {
	Name                  string
	Description           optional.Optional[string]
	DefaultModelProfileID ModelProfileID
	Tags                  []*common.Tag `modelg:"converter:json"`
}

type ModelSetUpdateParams struct {
	Name                  optional.Optional[string]
	Description           optional.Optional[string]
	DefaultModelProfileID optional.Optional[ModelProfileID]
	Tags                  optional.Optional[[]*common.Tag] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"model_set",
		"Model Set",
		"",

		"created_at", "Created At",

		"default_model_profile_id", "Default Model Profile Id",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
