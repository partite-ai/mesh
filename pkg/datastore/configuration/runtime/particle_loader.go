package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/particle"
	prt "github.com/partite-ai/particles/runtime"
)

// LocalParticleLoader is the local-mode implementation of particle.Loader:
// resolves a particle.ID by parsing it back to the typed install id, walking
// install → active artifact via the local configuration queries, and
// returning the manifest and (for Load) the unpacked artifact filesystem.
type LocalParticleLoader struct {
	installs  configuration.InstalledParticleQueries
	artifacts configuration.ParticleArtifactQueries
	blobs     *blob.Store[configuration.BlobID]
}

func NewLocalParticleLoader(
	installs configuration.InstalledParticleQueries,
	artifacts configuration.ParticleArtifactQueries,
	blobs *blob.Store[configuration.BlobID],
) *LocalParticleLoader {
	return &LocalParticleLoader{installs: installs, artifacts: artifacts, blobs: blobs}
}

var _ particle.Loader = (*LocalParticleLoader)(nil)

func (l *LocalParticleLoader) Manifest(ctx context.Context, id particle.ID) (*prt.Manifest, error) {
	_, artifact, err := l.resolveActiveArtifact(ctx, id)
	if err != nil || artifact == nil {
		return nil, err
	}
	return parseManifest(artifact.ManifestJSON)
}

func (l *LocalParticleLoader) Load(ctx context.Context, id particle.ID) (*particle.Loaded, error) {
	_, artifact, err := l.resolveActiveArtifact(ctx, id)
	if err != nil || artifact == nil {
		return nil, err
	}
	manifest, err := parseManifest(artifact.ManifestJSON)
	if err != nil {
		return nil, err
	}
	tarball, err := l.blobs.ReadAll(ctx, artifact.BlobID)
	if err != nil {
		return nil, fmt.Errorf("read artifact: %w", err)
	}
	fsys, err := particle.UnpackParticle(tarball)
	if err != nil {
		return nil, fmt.Errorf("unpack artifact: %w", err)
	}
	return &particle.Loaded{Manifest: manifest, FS: fsys}, nil
}

// resolveActiveArtifact parses the opaque ID, fetches the install, and then
// the active artifact. A missing install or missing
// artifact returns (nil, nil, nil) so callers can quietly skip the slot,
// matching the prior split-lookup semantics.
func (l *LocalParticleLoader) resolveActiveArtifact(
	ctx context.Context, id particle.ID,
) (*configuration.InstalledParticle, *configuration.ParticleArtifact, error) {
	installID, err := common.ParseID[configuration.InstalledParticle](string(id))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid installed_particle_id %q: %w", id, err)
	}
	install, err := l.installs.GetInstalledParticle(ctx, installID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("get installed particle: %w", err)
	}
	if install == nil {
		return nil, nil, nil
	}
	artifact, err := l.artifacts.GetParticleArtifact(ctx, install.ActiveArtifactID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return install, nil, nil
		}
		return nil, nil, fmt.Errorf("get particle artifact: %w", err)
	}
	return install, artifact, nil
}

func parseManifest(raw []byte) (*prt.Manifest, error) {
	m, err := prt.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}
