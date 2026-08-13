// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type InstalledParticleCreateParams struct {
	Name                     string
	ActiveArtifactID         ParticleArtifactID
	AcceptedCapabilitiesJSON []byte
}

type InstalledParticleUpdateParams struct {
	Name                     optional.Optional[string]
	ActiveArtifactID         optional.Optional[ParticleArtifactID]
	AcceptedCapabilitiesJSON optional.Optional[[]byte]
}

func init() {
	registerModelTableInfo(
		"installed_particle",
		"Particle",
		"Particles",

		"accepted_capabilities_json", "Accepted Capabilities Json",

		"active_artifact_id", "Active Artifact Id",

		"created_at", "Created At",

		"id", "Id",

		"name", "Name",

		"updated_at", "Updated At",
	)
}
