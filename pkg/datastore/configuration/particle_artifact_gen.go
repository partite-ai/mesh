// Generated source. DO NOT EDIT
package configuration

import ()

type ParticleArtifactCreateParams struct {
	Name           string `modelg:"immutable"`
	Version        string `modelg:"immutable"`
	ManifestJSON   []byte `modelg:"immutable"`
	BlobID         BlobID `modelg:"immutable"`
	ArtifactSHA256 string `modelg:"immutable" db:"artifact_sha256"`
}

func init() {
	registerModelTableInfo(
		"particle_artifact",
		"Particle Artifact",
		"",

		"artifact_sha256", "Artifact Sha 256",

		"blob_id", "Blob Id",

		"created_at", "Created At",

		"id", "Id",

		"manifest_json", "Manifest Json",

		"name", "Name",

		"version", "Version",
	)
}
