package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// LocalInstalledParticleMountsResolver is the local-mode implementation
// of particle.InstalledParticleMountsResolver. It reads the install row
// (for the optional kv binding) plus the mount table directly from the
// configuration DB, keyed by installed_particle_id, and loads each
// workspace from the registry.
type LocalInstalledParticleMountsResolver struct {
	installs   configuration.InstalledParticleQueries
	mounts     configuration.InstalledParticleMountQueries
	workspaces *workspace.Registry
}

// NewLocalInstalledParticleMountsResolver constructs the resolver.
func NewLocalInstalledParticleMountsResolver(
	installs configuration.InstalledParticleQueries,
	mounts configuration.InstalledParticleMountQueries,
	workspaces *workspace.Registry,
) *LocalInstalledParticleMountsResolver {
	return &LocalInstalledParticleMountsResolver{installs: installs, mounts: mounts, workspaces: workspaces}
}

// Resolve implements particle.InstalledParticleMountsResolver.
// KVWorkspace is left nil when the install row's kv_workspace_id
// column is NULL — that's a normal state for particles whose manifest
// doesn't grant the KV capability. The executor consults the manifest
// to decide whether to require the binding or wire an ephemeral KV.
func (r *LocalInstalledParticleMountsResolver) Resolve(ctx context.Context, installedID particle.ID) (*particle.InstalledParticleMounts, error) {
	id, err := common.ParseID[configuration.InstalledParticle](string(installedID))
	if err != nil {
		return nil, fmt.Errorf("parse installed particle id %q: %w", installedID, err)
	}
	install, err := r.installs.GetInstalledParticle(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("install %v not found", id)
		}
		return nil, fmt.Errorf("get install: %w", err)
	}
	mounts, err := r.mounts.FindInstalledParticleMountsForInstall(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("find mounts: %w", err)
	}

	ids := make([]configuration.WorkspaceID, 0, 1+len(mounts))
	if install.KvWorkspaceID.HasValue() {
		ids = append(ids, install.KvWorkspaceID.Value())
	}
	for _, m := range mounts {
		ids = append(ids, m.WorkspaceID)
	}
	loaded, err := r.workspaces.LoadMany(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load workspaces: %w", err)
	}

	out := &particle.InstalledParticleMounts{
		Mounts: make([]particle.Mount, 0, len(mounts)),
	}
	if install.KvWorkspaceID.HasValue() {
		kvID := install.KvWorkspaceID.Value()
		kvWorkspace, ok := loaded[kvID]
		if !ok {
			return nil, fmt.Errorf("kv workspace %v not found", kvID)
		}
		out.KVWorkspace = kvWorkspace
	}
	for _, m := range mounts {
		mountWorkspace, ok := loaded[m.WorkspaceID]
		if !ok {
			return nil, fmt.Errorf("mount %q workspace %v not found", m.MountName, m.WorkspaceID)
		}
		out.Mounts = append(out.Mounts, particle.Mount{
			MountName: m.MountName,
			Workspace: mountWorkspace,
		})
	}
	return out, nil
}
