// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

type MeshUpdateParams struct {
	Name          optional.Optional[string]
	Description   optional.Optional[string]
	MemoryStoreID optional.Optional[MemoryStoreID]
	Tags          optional.Optional[[]*common.Tag] `modelg:"converter:json"`
}

func init() {
	registerModelTableInfo(
		"mesh",
		"Mesh",
		"",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"memory_store_id", "Memory Store Id",

		"name", "Name",

		"tags", "Tags",

		"updated_at", "Updated At",
	)
}
