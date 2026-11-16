// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/optional"
)

type AssetCreateParams struct {
	ExposeToModel bool
	Size          int64
	Filename      string
	ContentType   string
	Data          optional.Optional[[]byte]
	BlobKey       optional.Optional[string]
}

type AssetUpdateParams struct {
	ExposeToModel optional.Optional[bool]
	Size          optional.Optional[int64]
	Filename      optional.Optional[string]
	ContentType   optional.Optional[string]
	Data          optional.Optional[[]byte]
	BlobKey       optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"asset",
		"Asset",
		"",

		"blob_key", "Blob Key",

		"content_type", "Content Type",

		"created_at", "Created At",

		"data", "Data",

		"expose_to_model", "Expose To Model",

		"filename", "Filename",

		"id", "Id",

		"size", "Size",
	)
}
