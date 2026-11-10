package runtime

import (
	"bytes"
	"context"
	"fmt"
	"net/url"

	prt "github.com/partite-ai/particles/runtime"

	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// RemoteParticleLoader is the cloud-mode implementation of particle.Loader.
// IDs flow through opaquely: the cloud-emitted ExternalRep is the URL path
// segment for installs and artifacts, so no parsing or re-encoding is
// needed. The optional BlobCache, keyed by ParticleArtifactInfo.BytesSHA256,
// short-circuits the bytes fetch when the same content is already on local
// disk.
type RemoteParticleLoader struct {
	rsc   *remoteStoreClient
	cache BlobCache
}

func NewRemoteParticleLoader(serverURL *url.URL, apiToken string, configCache *ConfigCache, blobCache BlobCache) *RemoteParticleLoader {
	return &RemoteParticleLoader{
		rsc: &remoteStoreClient{
			baseURL: serverURL, apiToken: apiToken, cache: configCache,
		},
		cache: blobCache,
	}
}

var _ particle.Loader = (*RemoteParticleLoader)(nil)

func (l *RemoteParticleLoader) Manifest(ctx context.Context, id particle.ID) (*prt.Manifest, error) {
	artifactID, err := l.activeArtifactID(ctx, id)
	if err != nil {
		return nil, err
	}
	if artifactID == "" {
		return nil, nil
	}
	info, err := l.artifactInfo(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	return parseManifest(info.ManifestJSON)
}

func (l *RemoteParticleLoader) Load(ctx context.Context, id particle.ID) (*particle.Loaded, error) {
	artifactID, err := l.activeArtifactID(ctx, id)
	if err != nil {
		return nil, err
	}
	if artifactID == "" {
		return nil, nil
	}
	info, err := l.artifactInfo(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	manifest, err := parseManifest(info.ManifestJSON)
	if err != nil {
		return nil, err
	}
	data, err := l.fetchBytes(ctx, artifactID, info.BytesSHA256)
	if err != nil {
		return nil, err
	}
	fsys, err := particle.UnpackParticle(data)
	if err != nil {
		return nil, fmt.Errorf("unpack artifact: %w", err)
	}
	return &particle.Loaded{Manifest: manifest, FS: fsys}, nil
}

// activeArtifactID resolves an install ID to its active artifact's opaque
// ID. Returns ("", nil) when the install is not found so callers can quietly
// skip the slot.
func (l *RemoteParticleLoader) activeArtifactID(ctx context.Context, id particle.ID) (string, error) {
	var info remotestore.InstalledParticleInfo
	if err := l.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/installed_particles/%s", url.PathEscape(string(id))),
		Target: &info,
	}); err != nil {
		return "", fmt.Errorf("fetch installed particle: %w", err)
	}
	if info.ActiveArtifactID == "" {
		return "", nil
	}
	return info.ActiveArtifactID, nil
}

func (l *RemoteParticleLoader) artifactInfo(ctx context.Context, id string) (*remotestore.ParticleArtifactInfo, error) {
	var info remotestore.ParticleArtifactInfo
	if err := l.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/particle_artifacts/%s", url.PathEscape(id)),
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("fetch artifact metadata: %w", err)
	}
	return &info, nil
}

func (l *RemoteParticleLoader) fetchBytes(ctx context.Context, id string, sha256Hex string) ([]byte, error) {
	return fetchArtifactBytes(ctx, l.rsc, l.cache, fmt.Sprintf("/particle_artifacts/%s/bytes", url.PathEscape(id)), sha256Hex)
}

func parseManifest(raw []byte) (*prt.Manifest, error) {
	m, err := prt.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}
