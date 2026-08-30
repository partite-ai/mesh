// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type InstalledParticleCreateParams struct {
	Name                     string
	ActiveArtifactID         ParticleArtifactID
	AcceptedCapabilitiesJSON []byte
	KvWorkspaceID            optional.Optional[WorkspaceID] `db:"kv_workspace_id"`
}

type InstalledParticleUpdateParams struct {
	Name                     optional.Optional[string]
	ActiveArtifactID         optional.Optional[ParticleArtifactID]
	AcceptedCapabilitiesJSON optional.Optional[[]byte]
	KvWorkspaceID            optional.Optional[WorkspaceID] `db:"kv_workspace_id"`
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

		"kv_workspace_id", "Kv Workspace Id",

		"name", "Name",

		"updated_at", "Updated At",
	)
}
