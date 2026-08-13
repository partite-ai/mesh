package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	creds "github.com/partite-ai/particles/credentials"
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

func NewRemoteParticleLoader(serverURL *url.URL, apiKeyID, apiKeySecret string, cache BlobCache) *RemoteParticleLoader {
	return &RemoteParticleLoader{
		rsc: &remoteStoreClient{
			baseURL: serverURL, apiKeyID: apiKeyID, apiKeySecret: apiKeySecret,
		},
		cache: cache,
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

// fetchBytes resolves artifact bytes. When a cache is configured and the
// info carries a content hash, it tries the cache first; on miss it fetches
// from /bytes, verifies the hash, and writes back. Without a cache or a
// hash, falls through to a plain fetch (no verification).
func (l *RemoteParticleLoader) fetchBytes(ctx context.Context, id string, sha256Hex string) ([]byte, error) {
	if l.cache != nil && sha256Hex != "" {
		if data, ok, err := l.cache.Get(ctx, sha256Hex); err != nil {
			return nil, fmt.Errorf("blob cache lookup: %w", err)
		} else if ok {
			return data, nil
		}
	}

	data, err := l.rsc.GetRaw(ctx, requestInfo{
		Path: fmt.Sprintf("/particle_artifacts/%s/bytes", url.PathEscape(id)),
	})
	if err != nil {
		return nil, fmt.Errorf("fetch artifact bytes: %w", err)
	}

	if sha256Hex != "" {
		got := hashHex(data)
		if got != sha256Hex {
			return nil, fmt.Errorf("artifact %s: byte hash mismatch (claimed %s, got %s)", id, sha256Hex, got)
		}
		if l.cache != nil {
			if err := l.cache.Put(ctx, sha256Hex, data); err != nil {
				// A failed write shouldn't fail the dispatch — the
				// caller already has the verified bytes in hand. Surface
				// it as a non-fatal note via the returned data; logging
				// happens in cmd/server where slog is plumbed in.
				return data, nil
			}
		}
	}

	return data, nil
}

func parseManifest(raw []byte) (*prt.Manifest, error) {
	m, err := prt.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}

// ParticleCredentialBackend is the cloud-mode factory that produces per-install
// creds.Store views over the control-plane HTTP API. The runtime path needs
// read ops + WriteSecrets (for OAuth token rotation). Mutating ops that mesh
// shouldn't be performing in cloud mode (Put, Delete, DeleteSecret) return an
// explicit error from the scoped Store; install setup and credential lifecycle
// happen via GraphQL on the cloud side.
type ParticleCredentialBackend struct {
	rsc *remoteStoreClient
}

func NewParticleCredentialBackend(serverURL *url.URL, apiKeyID, apiKeySecret string) *ParticleCredentialBackend {
	return &ParticleCredentialBackend{rsc: &remoteStoreClient{
		baseURL: serverURL, apiKeyID: apiKeyID, apiKeySecret: apiKeySecret,
	}}
}

// Scoped returns a creds.Store bound to one installed particle.
func (b *ParticleCredentialBackend) Scoped(installedID particle.ID) creds.Store {
	return &particleCredentialStore{backend: b, installedID: installedID}
}

type particleCredentialStore struct {
	backend     *ParticleCredentialBackend
	installedID particle.ID
}

var _ creds.Store = (*particleCredentialStore)(nil)

// fetchByID hits the by-id endpoint and verifies the row belongs to this
// store's install. Returns ErrNotFound on either condition mismatch.
func (s *particleCredentialStore) fetchByID(ctx context.Context, externalID string) (*remotestore.ParticleCredentialInfo, error) {
	info, err := fetchCredentialInfoByID(ctx, s.backend.rsc, externalID)
	if err != nil {
		return nil, err
	}
	if info.InstalledParticleID != string(s.installedID) {
		return nil, creds.ErrNotFound
	}
	return info, nil
}

func (s *particleCredentialStore) GetByName(ctx context.Context, name string) (creds.Descriptor, error) {
	info, err := fetchCredentialInfoByName(ctx, s.backend.rsc, s.installedID, name)
	if err != nil {
		return creds.Descriptor{}, err
	}
	return descriptorFromInfo(info)
}

func (s *particleCredentialStore) GetByID(ctx context.Context, id string) (creds.Descriptor, error) {
	info, err := s.fetchByID(ctx, id)
	if err != nil {
		return creds.Descriptor{}, err
	}
	return descriptorFromInfo(info)
}

func (s *particleCredentialStore) List(ctx context.Context) ([]creds.ListEntry, error) {
	summaries, err := fetchCredentialSummaries(ctx, s.backend.rsc, s.installedID)
	if err != nil {
		return nil, err
	}
	out := make([]creds.ListEntry, 0, len(summaries))
	for _, sum := range summaries {
		out = append(out, creds.ListEntry{
			ID:     sum.ID,
			Name:   sum.Name,
			Method: sum.Method,
			Kind:   creds.Kind(sum.Kind),
		})
	}
	return out, nil
}

func (s *particleCredentialStore) ConfiguredMethod(ctx context.Context, name string) (string, error) {
	info, err := fetchCredentialInfoByName(ctx, s.backend.rsc, s.installedID, name)
	if err != nil {
		if errors.Is(err, creds.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	return info.Method, nil
}

func (s *particleCredentialStore) ReadSecret(ctx context.Context, id string, role creds.SecretRole) ([]byte, error) {
	info, err := s.fetchByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v, ok := info.Secrets[string(role)]
	if !ok {
		return nil, creds.ErrSecretNotSet
	}
	return v, nil
}

// WriteSecrets POSTs a partial-secret update to the cloud. The upstream
// credentials manager calls this during OAuth token refresh — that's the
// only write path mesh needs in cloud mode.
func (s *particleCredentialStore) WriteSecrets(ctx context.Context, id string, secrets ...creds.Secret) error {
	if _, err := s.fetchByID(ctx, id); err != nil {
		return err
	}
	payload := make(map[string][]byte, len(secrets))
	for _, sec := range secrets {
		if sec.Role == "" {
			return fmt.Errorf("particle: WriteSecrets: empty role")
		}
		payload[string(sec.Role)] = sec.Value
	}
	return s.backend.rsc.Post(ctx, requestInfo{
		Path: fmt.Sprintf("/particle_credentials/%s/secrets", url.PathEscape(id)),
	}, payload)
}

// Put / Delete / DeleteSecret are not supported in cloud mode — install
// setup and credential lifecycle happen via GraphQL on the cloud side.
// Returning a clear error here surfaces a coding bug if anything calls them.

func (s *particleCredentialStore) Put(context.Context, string, string, creds.Metadata, ...creds.Secret) (creds.Descriptor, error) {
	return creds.Descriptor{}, errors.New("particle: cloud-mode credential store does not support Put — credentials are managed via the control plane")
}

func (s *particleCredentialStore) Delete(context.Context, string) error {
	return errors.New("particle: cloud-mode credential store does not support Delete — credentials are managed via the control plane")
}

func (s *particleCredentialStore) DeleteSecret(context.Context, string, creds.SecretRole) error {
	return errors.New("particle: cloud-mode credential store does not support DeleteSecret — credentials are managed via the control plane")
}

// --- shared helpers --------------------------------------------------------

func fetchCredentialInfoByName(ctx context.Context, rsc *remoteStoreClient, id particle.ID, name string) (*remotestore.ParticleCredentialInfo, error) {
	var info remotestore.ParticleCredentialInfo
	if err := rsc.Get(ctx, requestInfo{
		Path: fmt.Sprintf("/installed_particles/%s/credentials/%s",
			url.PathEscape(string(id)), url.PathEscape(name)),
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("fetch credential: %w", err)
	}
	if info.Method == "" {
		return nil, creds.ErrNotFound
	}
	return &info, nil
}

func fetchCredentialInfoByID(ctx context.Context, rsc *remoteStoreClient, id string) (*remotestore.ParticleCredentialInfo, error) {
	var info remotestore.ParticleCredentialInfo
	if err := rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/particle_credentials/%s", url.PathEscape(id)),
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("fetch credential by id: %w", err)
	}
	if info.Method == "" {
		return nil, creds.ErrNotFound
	}
	return &info, nil
}

func descriptorFromInfo(info *remotestore.ParticleCredentialInfo) (creds.Descriptor, error) {
	meta, err := decodeMetadataEnvelope(info.MetadataJSON)
	if err != nil {
		return creds.Descriptor{}, err
	}
	return creds.Descriptor{
		ID:     info.ID,
		Name:   info.Name,
		Method: info.Method,
		Meta:   meta,
	}, nil
}

func fetchCredentialSummaries(ctx context.Context, rsc *remoteStoreClient, id particle.ID) ([]*remotestore.ParticleCredentialSummary, error) {
	var out []*remotestore.ParticleCredentialSummary
	if err := rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/installed_particles/%s/credentials", url.PathEscape(string(id))),
		Target: &out,
	}); err != nil {
		return nil, fmt.Errorf("list credentials: %w", err)
	}
	return out, nil
}

// metadataEnvelope matches the local persisted envelope in
// pkg/datastore/configuration/runtime/particle_credentials.go. Kept in sync
// so the cloud can ship the same JSON blob unchanged.
type metadataEnvelope struct {
	Kind creds.Kind      `json:"kind"`
	Body json.RawMessage `json:"body"`
}

func decodeMetadataEnvelope(data []byte) (creds.Metadata, error) {
	var env metadataEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("decode envelope: %w", err)
	}
	switch env.Kind {
	case creds.KindBasic:
		var m creds.BasicMeta
		if err := json.Unmarshal(env.Body, &m); err != nil {
			return nil, err
		}
		return m, nil
	case creds.KindAPIKey:
		var m creds.APIKeyMeta
		if err := json.Unmarshal(env.Body, &m); err != nil {
			return nil, err
		}
		return m, nil
	case creds.KindSigningKey:
		var m creds.SigningKeyMeta
		if err := json.Unmarshal(env.Body, &m); err != nil {
			return nil, err
		}
		return m, nil
	case creds.KindRaw:
		var m creds.RawMeta
		if err := json.Unmarshal(env.Body, &m); err != nil {
			return nil, err
		}
		return m, nil
	case creds.KindOAuth2:
		var m creds.OAuth2Meta
		if err := json.Unmarshal(env.Body, &m); err != nil {
			return nil, err
		}
		return m, nil
	default:
		return nil, fmt.Errorf("unsupported metadata kind %q", env.Kind)
	}
}
