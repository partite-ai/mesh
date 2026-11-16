// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/optional"
)

type AssetCreateParams struct {
	ExposeToModel bool
	Filename      string
	ContentType   string
	BlobID        BlobID
}

type AssetUpdateParams struct {
	ExposeToModel optional.Optional[bool]
	Filename      optional.Optional[string]
	ContentType   optional.Optional[string]
	BlobID        optional.Optional[BlobID]
}

func init() {
	registerModelTableInfo(
		"asset",
		"Asset",
		"",

		"blob_id", "Blob Id",

		"content_type", "Content Type",

		"created_at", "Created At",

		"expose_to_model", "Expose To Model",

		"filename", "Filename",

		"id", "Id",
	)
}
