// Generated source. DO NOT EDIT
package configuration

import ()

type ParticleArtifactCreateParams struct {
	Name          string `modelg:"immutable"`
	Version       string `modelg:"immutable"`
	ManifestJSON  []byte `modelg:"immutable"`
	ArtifactBytes []byte `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"particle_artifact",
		"Particle Artifact",
		"",

		"artifact_bytes", "Artifact Bytes",

		"created_at", "Created At",

		"id", "Id",

		"manifest_json", "Manifest Json",

		"name", "Name",

		"version", "Version",
	)
}
