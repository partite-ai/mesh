package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/partite-ai/mesh/pkg/artifactcache"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/particle"
	prt "github.com/partite-ai/particles/runtime"
)

// LocalParticleLoader is the local-mode implementation of particle.Loader:
// resolves a particle.ID by parsing it back to the typed install id, walking
// install → active artifact via the local configuration queries, and
// returning the manifest and (for Load) a way to open the artifact's files.
//
// With an artifact cache, an artifact is downloaded once to local disk and
// its files are read from there. Without one, the blob store must open the
// artifact as a blob.RangeReader, as one on local disk does, and its files are
// read in place.
type LocalParticleLoader struct {
	installs  configuration.InstalledParticleQueries
	artifacts configuration.ParticleArtifactQueries
	blobs     *blob.Store[configuration.BlobID]
	cache     *artifactcache.Cache
}

// NewLocalParticleLoader returns a loader; cache may be nil.
func NewLocalParticleLoader(
	installs configuration.InstalledParticleQueries,
	artifacts configuration.ParticleArtifactQueries,
	blobs *blob.Store[configuration.BlobID],
	cache *artifactcache.Cache,
) *LocalParticleLoader {
	return &LocalParticleLoader{installs: installs, artifacts: artifacts, blobs: blobs, cache: cache}
}

var _ particle.Loader = (*LocalParticleLoader)(nil)

func (l *LocalParticleLoader) Manifest(ctx context.Context, id particle.ID) (*prt.Manifest, error) {
	artifact, err := activeArtifact(ctx, l.installs, l.artifacts, id)
	if err != nil || artifact == nil {
		return nil, err
	}
	return parseManifest(artifact.ManifestJSON)
}

func (l *LocalParticleLoader) Load(ctx context.Context, id particle.ID) (*particle.Loaded, error) {
	artifact, err := activeArtifact(ctx, l.installs, l.artifacts, id)
	if err != nil || artifact == nil {
		return nil, err
	}
	manifest, err := parseManifest(artifact.ManifestJSON)
	if err != nil {
		return nil, err
	}
	content, err := l.blobs.OpenHandle(ctx, artifact.BlobID)
	if err != nil {
		return nil, fmt.Errorf("read artifact: %w", err)
	}
	openFiles := func(ctx context.Context) (fs.FS, io.Closer, error) {
		if l.cache == nil {
			opened, size, err := content.Open(ctx)
			if err != nil {
				return nil, nil, fmt.Errorf("read artifact: %w", err)
			}
			tarball, ok := opened.(blob.RangeReader)
			if !ok {
				opened.Close()
				return nil, nil, errors.New("the blob store can't read an artifact in place, so particles need an artifact cache")
			}
			fsys, err := particle.UnpackParticle(tarball, size)
			if err != nil {
				tarball.Close()
				return nil, nil, fmt.Errorf("unpack artifact: %w", err)
			}
			return fsys, tarball, nil
		}
		file, err := l.cache.Open(ctx, artifact.ArtifactSHA256, func(ctx context.Context) (io.ReadCloser, error) {
			opened, _, err := content.Open(ctx)
			return opened, err
		})
		if err != nil {
			return nil, nil, fmt.Errorf("read artifact: %w", err)
		}
		stat, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, nil, err
		}
		fsys, err := particle.UnpackParticle(file, stat.Size())
		if err != nil {
			file.Close()
			return nil, nil, fmt.Errorf("unpack artifact: %w", err)
		}
		return fsys, file, nil
	}
	return &particle.Loaded{
		Manifest:       manifest,
		OpenFiles:      openFiles,
		ArtifactID:     artifact.ID.ExternalRepresentation(),
		ArtifactSHA256: artifact.ArtifactSHA256,
	}, nil
}

// activeArtifact parses the opaque ID, fetches the install, and then its
// active artifact. A missing install or missing artifact returns (nil, nil) so
// callers can quietly skip the slot.
func activeArtifact(
	ctx context.Context,
	installs configuration.InstalledParticleQueries,
	artifacts configuration.ParticleArtifactQueries,
	id particle.ID,
) (*configuration.ParticleArtifact, error) {
	installID, err := common.ParseID[configuration.InstalledParticle](string(id))
	if err != nil {
		return nil, fmt.Errorf("invalid installed_particle_id %q: %w", id, err)
	}
	install, err := installs.GetInstalledParticle(ctx, installID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get installed particle: %w", err)
	}
	if install == nil {
		return nil, nil
	}
	artifact, err := artifacts.GetParticleArtifact(ctx, install.ActiveArtifactID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get particle artifact: %w", err)
	}
	return artifact, nil
}

// LocalParticleManifests reads the manifests of installed particles from the
// local configuration queries. A manifest is kept with its artifact's row, so
// it reads no artifact bytes.
type LocalParticleManifests struct {
	installs  configuration.InstalledParticleQueries
	artifacts configuration.ParticleArtifactQueries
}

func NewLocalParticleManifests(
	installs configuration.InstalledParticleQueries,
	artifacts configuration.ParticleArtifactQueries,
) *LocalParticleManifests {
	return &LocalParticleManifests{installs: installs, artifacts: artifacts}
}

var _ particle.ManifestReader = (*LocalParticleManifests)(nil)

func (m *LocalParticleManifests) Manifest(ctx context.Context, id particle.ID) (*prt.Manifest, error) {
	artifact, err := activeArtifact(ctx, m.installs, m.artifacts, id)
	if err != nil || artifact == nil {
		return nil, err
	}
	return parseManifest(artifact.ManifestJSON)
}

func parseManifest(raw []byte) (*prt.Manifest, error) {
	m, err := prt.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}
