package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/particle"
	creds "github.com/partite-ai/particles/credentials"
)

// ParticleCredentialBackend is the mesh-side factory that produces a
// per-install credentials.Store. The upstream particles runtime hands the
// Store a manifest-name-keyed view of credentials; mesh has multiple installs
// per manifest name, so the discriminator we need (install id) is captured
// here at construction and baked into the returned Store value.
type ParticleCredentialBackend struct {
	creds   configuration.ParticleCredentialQueries
	secrets configuration.ParticleCredentialSecretQueries
}

func NewParticleCredentialBackend(
	c configuration.ParticleCredentialQueries,
	s configuration.ParticleCredentialSecretQueries,
) *ParticleCredentialBackend {
	return &ParticleCredentialBackend{creds: c, secrets: s}
}

// Scoped returns a credentials.Store bound to one installed particle.
func (b *ParticleCredentialBackend) Scoped(installedID particle.ID) creds.Store {
	parsed, err := common.ParseID[configuration.InstalledParticle](string(installedID))
	if err != nil {
		return &unresolvedCredentialStore{}
	}
	return &particleCredentialStore{backend: b, installedID: parsed}
}

// unresolvedCredentialStore is the no-op store returned when Scoped receives
// an ID this backend cannot resolve. Every method that touches a credential
// returns ErrNotFound; List returns empty.
type unresolvedCredentialStore struct{}

var _ creds.Store = (*unresolvedCredentialStore)(nil)

func (unresolvedCredentialStore) Put(context.Context, string, string, creds.Metadata, ...creds.Secret) (creds.Descriptor, error) {
	return creds.Descriptor{}, creds.ErrNotFound
}
func (unresolvedCredentialStore) GetByName(context.Context, string) (creds.Descriptor, error) {
	return creds.Descriptor{}, creds.ErrNotFound
}
func (unresolvedCredentialStore) GetByID(context.Context, string) (creds.Descriptor, error) {
	return creds.Descriptor{}, creds.ErrNotFound
}
func (unresolvedCredentialStore) List(context.Context) ([]creds.ListEntry, error) { return nil, nil }
func (unresolvedCredentialStore) Delete(context.Context, string) error            { return nil }
func (unresolvedCredentialStore) ConfiguredMethod(context.Context, string) (string, error) {
	return "", nil
}
func (unresolvedCredentialStore) ReadSecret(context.Context, string, creds.SecretRole) ([]byte, error) {
	return nil, creds.ErrNotFound
}
func (unresolvedCredentialStore) WriteSecrets(context.Context, string, ...creds.Secret) error {
	return creds.ErrNotFound
}
func (unresolvedCredentialStore) DeleteSecret(context.Context, string, creds.SecretRole) error {
	return nil
}

// particleCredentialStore is the install-bound creds.Store handed to the
// particles runtime (and to mesh's install-setup code path) for a single
// installed particle.
//
// One credential per name: a single installed particle can declare multiple
// named credentials in its manifest (e.g. "github", "openai"), each configured
// to one method (e.g. "pat", "oauth").
//
// Identity: credentials.Descriptor.ID is the stable handle, backed by the
// credential row's synthetic PK (ParticleCredentialID) externalized via
// common.EntityID's prefix encoding. Names can be reused across re-installs;
// the synthetic ID can't.
type particleCredentialStore struct {
	backend     *ParticleCredentialBackend
	installedID configuration.InstalledParticleID
}

var _ creds.Store = (*particleCredentialStore)(nil)

// resolveCredentialID parses an external credential ID and looks up the row.
// Validates that the row belongs to this store's install — a caller using an
// ID from a different install gets ErrNotFound, not someone else's data.
func (s *particleCredentialStore) resolveCredentialID(ctx context.Context, externalID string) (*configuration.ParticleCredential, error) {
	credID, err := common.ParseID[configuration.ParticleCredential](externalID)
	if err != nil {
		return nil, creds.ErrNotFound
	}
	row, err := s.backend.creds.GetParticleCredentialByID(ctx, credID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, creds.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get credential by id: %w", err)
	}
	if row.InstalledParticleID != s.installedID {
		return nil, creds.ErrNotFound
	}
	return row, nil
}

// Put writes the credential metadata and any initial secrets atomically.
// Replaces any prior credential under the same name: when the method changes,
// prior secrets for that name are wiped first.
func (s *particleCredentialStore) Put(
	ctx context.Context, name, method string,
	meta creds.Metadata, secrets ...creds.Secret,
) (creds.Descriptor, error) {
	if meta == nil {
		return creds.Descriptor{}, fmt.Errorf("particle: Put requires non-nil Metadata")
	}
	if name == "" {
		return creds.Descriptor{}, fmt.Errorf("particle: Put requires non-empty name")
	}
	if method == "" {
		return creds.Descriptor{}, fmt.Errorf("particle: Put requires non-empty method")
	}
	for i, sec := range secrets {
		if sec.Role == "" {
			return creds.Descriptor{}, fmt.Errorf("particle: Put: secrets[%d] has empty Role", i)
		}
	}

	metaJSON, err := encodeMetadata(meta)
	if err != nil {
		return creds.Descriptor{}, fmt.Errorf("encode metadata: %w", err)
	}

	// Method switch wipes secrets for this name; same-method reconfigure
	// preserves any secrets the caller didn't pass.
	prior, err := s.backend.creds.GetParticleCredential(ctx, s.installedID, name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// First write for this name; no prior secrets to clear.
	case err != nil:
		return creds.Descriptor{}, fmt.Errorf("get prior credential: %w", err)
	case prior.MethodName != method:
		if err := s.backend.secrets.DeleteAllParticleCredentialSecrets(ctx, s.installedID, name); err != nil {
			return creds.Descriptor{}, fmt.Errorf("clear prior secrets: %w", err)
		}
	}
	row, err := s.backend.creds.UpsertParticleCredential(ctx, s.installedID, name, method, metaJSON)
	if err != nil {
		return creds.Descriptor{}, fmt.Errorf("upsert credential: %w", err)
	}
	for _, sec := range secrets {
		if err := s.backend.secrets.UpsertParticleCredentialSecret(ctx, s.installedID, name, string(sec.Role), sec.Value); err != nil {
			return creds.Descriptor{}, fmt.Errorf("write secret %q: %w", sec.Role, err)
		}
	}

	return creds.Descriptor{
		ID:     row.ID.ExternalRepresentation(),
		Name:   row.Name,
		Method: row.MethodName,
		Meta:   meta,
	}, nil
}

func (s *particleCredentialStore) GetByName(ctx context.Context, name string) (creds.Descriptor, error) {
	row, err := s.backend.creds.GetParticleCredential(ctx, s.installedID, name)
	if errors.Is(err, sql.ErrNoRows) {
		return creds.Descriptor{}, creds.ErrNotFound
	}
	if err != nil {
		return creds.Descriptor{}, fmt.Errorf("get credential: %w", err)
	}
	return s.toDescriptor(row)
}

func (s *particleCredentialStore) GetByID(ctx context.Context, id string) (creds.Descriptor, error) {
	row, err := s.resolveCredentialID(ctx, id)
	if err != nil {
		return creds.Descriptor{}, err
	}
	return s.toDescriptor(row)
}

func (s *particleCredentialStore) List(ctx context.Context) ([]creds.ListEntry, error) {
	rows, err := s.backend.creds.FindParticleCredentials(ctx, s.installedID)
	if err != nil {
		return nil, fmt.Errorf("list credentials: %w", err)
	}
	out := make([]creds.ListEntry, 0, len(rows))
	for _, row := range rows {
		meta, err := decodeMetadata(row.MetadataJSON)
		if err != nil {
			return nil, fmt.Errorf("decode metadata for %q: %w", row.Name, err)
		}
		out = append(out, creds.ListEntry{
			ID:     row.ID.ExternalRepresentation(),
			Name:   row.Name,
			Method: row.MethodName,
			Kind:   meta.Kind(),
		})
	}
	return out, nil
}

func (s *particleCredentialStore) Delete(ctx context.Context, id string) error {
	row, err := s.resolveCredentialID(ctx, id)
	if err != nil {
		if errors.Is(err, creds.ErrNotFound) {
			return nil // idempotent
		}
		return err
	}
	if err := s.backend.creds.DeleteParticleCredential(ctx, row.InstalledParticleID, row.Name); err != nil {
		return fmt.Errorf("delete credential: %w", err)
	}
	return nil
}

func (s *particleCredentialStore) ConfiguredMethod(ctx context.Context, name string) (string, error) {
	row, err := s.backend.creds.GetParticleCredential(ctx, s.installedID, name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get credential: %w", err)
	}
	return row.MethodName, nil
}

func (s *particleCredentialStore) ReadSecret(ctx context.Context, id string, role creds.SecretRole) ([]byte, error) {
	row, err := s.resolveCredentialID(ctx, id)
	if err != nil {
		return nil, err
	}
	v, err := s.backend.secrets.GetParticleCredentialSecret(ctx, row.InstalledParticleID, row.Name, string(role))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, creds.ErrSecretNotSet
	}
	if err != nil {
		return nil, fmt.Errorf("read secret: %w", err)
	}
	return v, nil
}

func (s *particleCredentialStore) WriteSecrets(ctx context.Context, id string, secrets ...creds.Secret) error {
	row, err := s.resolveCredentialID(ctx, id)
	if err != nil {
		return err
	}
	for _, sec := range secrets {
		if sec.Role == "" {
			return fmt.Errorf("particle: WriteSecrets: empty role")
		}
		if err := s.backend.secrets.UpsertParticleCredentialSecret(ctx, row.InstalledParticleID, row.Name, string(sec.Role), sec.Value); err != nil {
			return fmt.Errorf("write secret %q: %w", sec.Role, err)
		}
	}
	return nil
}

func (s *particleCredentialStore) DeleteSecret(ctx context.Context, id string, role creds.SecretRole) error {
	row, err := s.resolveCredentialID(ctx, id)
	if err != nil {
		if errors.Is(err, creds.ErrNotFound) {
			return nil // idempotent
		}
		return err
	}
	return s.backend.secrets.DeleteParticleCredentialSecret(ctx, row.InstalledParticleID, row.Name, string(role))
}

func (s *particleCredentialStore) toDescriptor(row *configuration.ParticleCredential) (creds.Descriptor, error) {
	meta, err := decodeMetadata(row.MetadataJSON)
	if err != nil {
		return creds.Descriptor{}, fmt.Errorf("decode metadata: %w", err)
	}
	return creds.Descriptor{
		ID:     row.ID.ExternalRepresentation(),
		Name:   row.Name,
		Method: row.MethodName,
		Meta:   meta,
	}, nil
}

// --- metadata codec ----------------------------------------------------------

type metadataEnvelope struct {
	Kind creds.Kind      `json:"kind"`
	Body json.RawMessage `json:"body"`
}

func encodeMetadata(m creds.Metadata) ([]byte, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(metadataEnvelope{Kind: m.Kind(), Body: body})
}

func decodeMetadata(data []byte) (creds.Metadata, error) {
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
