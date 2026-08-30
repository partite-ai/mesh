package graph

import (
	"bytes"
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	prt "github.com/partite-ai/particles/runtime"
)

// writeInstalledParticleMounts replaces the mount rows for an install
// with the supplied list. Idempotent: callers use it for both create
// (no existing rows) and update (replace-all). Mount names must
// already be validated against the manifest by the caller; this
// function trusts its inputs.
func (r *mutationResolver) writeInstalledParticleMounts(
	ctx context.Context,
	installID configuration.InstalledParticleID,
	mounts []*model.NewInstalledParticleMount,
) error {
	if err := r.installedParticleMountQueries.DeleteInstalledParticleMountsForInstall(ctx, installID); err != nil {
		return fmt.Errorf("delete old mounts: %w", err)
	}
	for _, m := range mounts {
		if m == nil {
			continue
		}
		_, err := r.installedParticleMountQueries.CreateInstalledParticleMount(ctx, &configuration.InstalledParticleMountCreateParams{
			InstalledParticleID: installID,
			MountName:           m.MountName,
			WorkspaceID:         m.WorkspaceID,
		})
		if err != nil {
			return fmt.Errorf("create mount %q: %w", m.MountName, err)
		}
	}
	return nil
}

// validateMountBindings rejects bindings that duplicate a mount name
// or name a mount the manifest doesn't declare.
func validateMountBindings(manifest *prt.Manifest, mounts []*model.NewInstalledParticleMount) error {
	if len(mounts) == 0 {
		return nil
	}
	declared := manifest.Capabilities.Filesystem.Mounts
	seen := make(map[string]struct{}, len(mounts))
	for _, m := range mounts {
		if m == nil {
			continue
		}
		if _, dup := seen[m.MountName]; dup {
			return fmt.Errorf("duplicate mount name %q", m.MountName)
		}
		seen[m.MountName] = struct{}{}
		if _, ok := declared[m.MountName]; !ok {
			return fmt.Errorf("mount name %q not declared in manifest", m.MountName)
		}
	}
	return nil
}

// parseInstallManifest loads the manifest of the install's active
// artifact for mount-name validation at install create/update time.
func (r *mutationResolver) parseInstallManifest(ctx context.Context, artifactID configuration.ParticleArtifactID) (*prt.Manifest, error) {
	artifact, err := r.particleArtifactQueries.GetParticleArtifact(ctx, artifactID)
	if err != nil {
		return nil, fmt.Errorf("get artifact for manifest: %w", err)
	}
	if artifact == nil {
		return nil, fmt.Errorf("artifact %v not found", artifactID)
	}
	manifest, err := prt.ParseManifest(bytes.NewReader(artifact.ManifestJSON))
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &manifest, nil
}
