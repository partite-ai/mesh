// Generated source. DO NOT EDIT
package configuration

import ()

type WebhookHandlerArtifactCreateParams struct {
	BlobID         BlobID `modelg:"immutable"`
	ArtifactSHA256 string `modelg:"immutable" db:"artifact_sha256"`
}

func init() {
	registerModelTableInfo(
		"webhook_handler_artifact",
		"Webhook Handler Artifact",
		"",

		"artifact_sha256", "Artifact Sha 256",

		"artifact_size", "Artifact Size",

		"blob_id", "Blob Id",

		"created_at", "Created At",

		"id", "Id",
	)
}
