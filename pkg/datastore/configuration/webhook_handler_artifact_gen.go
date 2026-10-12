// Generated source. DO NOT EDIT
package configuration

import ()

type WebhookHandlerArtifactCreateParams struct {
	ArtifactBytes  []byte `modelg:"immutable"`
	ArtifactSHA256 string `modelg:"immutable" db:"artifact_sha256"`
}

func init() {
	registerModelTableInfo(
		"webhook_handler_artifact",
		"Webhook Handler Artifact",
		"",

		"artifact_bytes", "Artifact Bytes",

		"artifact_sha256", "Artifact Sha 256",

		"artifact_size", "Artifact Size",

		"created_at", "Created At",

		"id", "Id",
	)
}
