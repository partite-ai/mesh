// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type InstalledParticleMountCreateParams struct {
	InstalledParticleID InstalledParticleID `modelg:"immutable"`
	MountName           string              `modelg:"immutable"`
	WorkspaceID         WorkspaceID
}

type InstalledParticleMountUpdateParams struct {
	WorkspaceID optional.Optional[WorkspaceID]
}

func init() {
	registerModelTableInfo(
		"installed_particle_mount",
		"Installed Particle Mount",
		"",

		"created_at", "Created At",

		"id", "Id",

		"installed_particle_id", "Installed Particle Id",

		"mount_name", "Mount Name",

		"updated_at", "Updated At",

		"workspace_id", "Workspace Id",
	)
}
