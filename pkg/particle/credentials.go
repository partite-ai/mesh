package particle

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/credential"
	creds "github.com/partite-ai/particles/credentials"
)

// OAuth2FlowClientCredentials marks an OAuth2Meta whose token is minted with
// the client's own credentials. The particles library names no such flow.
const OAuth2FlowClientCredentials = "client-credentials"

// credentialStore is the creds.Store of one installed particle, over the
// credential service.
//
// The service keeps OAuth tokens current, so the particle runtime never holds
// a refresh token. Where the runtime would read one to hand to its refresher,
// it gets a handle that names the credential, and credentialRefresher asks the
// service. The runtime then writes back what the refresher returned; the
// service has stored it already, so those writes are dropped.
type credentialStore struct {
	service credential.Service
	owner   credential.Owner
}

var _ creds.Store = (*credentialStore)(nil)

// CredentialOwnerKind is the owner kind of an installed particle's
// credentials.
const CredentialOwnerKind credential.OwnerKind = "installed_particle"

// NewCredentialStore returns the credential store of an installed particle.
func NewCredentialStore(service credential.Service, installedID ID) creds.Store {
	return &credentialStore{
		service: service,
		owner:   credential.Owner{Kind: CredentialOwnerKind, ID: string(installedID)},
	}
}

func (s *credentialStore) key(name string) credential.Key {
	return credential.Key{Owner: s.owner, Name: name}
}

// A credential's id is its name in hex: the library wants an id with no
// punctuation, and a name may have some.
func credentialID(name string) string { return hex.EncodeToString([]byte(name)) }

func credentialName(id string) (string, error) {
	name, err := hex.DecodeString(id)
	if err != nil {
		return "", creds.ErrNotFound
	}
	return string(name), nil
}

func (s *credentialStore) Put(ctx context.Context, name, method string, meta creds.Metadata, secrets ...creds.Secret) (creds.Descriptor, error) {
	if meta == nil || name == "" || method == "" {
		return creds.Descriptor{}, errors.New("a particle credential needs a name, a method and metadata")
	}
	stored, err := toCredential(method, meta, secrets)
	if err != nil {
		return creds.Descriptor{}, err
	}
	if err := s.service.Put(ctx, s.key(name), stored); err != nil {
		return creds.Descriptor{}, err
	}
	return creds.Descriptor{ID: credentialID(name), Name: name, Method: method, Meta: meta}, nil
}

func (s *credentialStore) GetByName(ctx context.Context, name string) (creds.Descriptor, error) {
	described, err := s.service.Describe(ctx, s.key(name))
	if err != nil {
		return creds.Descriptor{}, storeError(err)
	}
	return toDescriptor(described)
}

func (s *credentialStore) GetByID(ctx context.Context, id string) (creds.Descriptor, error) {
	name, err := credentialName(id)
	if err != nil {
		return creds.Descriptor{}, err
	}
	return s.GetByName(ctx, name)
}

func (s *credentialStore) List(ctx context.Context) ([]creds.ListEntry, error) {
	listed, err := s.service.List(ctx, s.owner)
	if err != nil {
		return nil, err
	}
	entries := make([]creds.ListEntry, 0, len(listed))
	for _, described := range listed {
		descriptor, err := toDescriptor(described)
		if err != nil {
			return nil, err
		}
		entries = append(entries, creds.ListEntry{
			ID:     descriptor.ID,
			Name:   descriptor.Name,
			Method: descriptor.Method,
			Kind:   descriptor.Meta.Kind(),
		})
	}
	return entries, nil
}

func (s *credentialStore) Delete(ctx context.Context, id string) error {
	name, err := credentialName(id)
	if err != nil {
		return nil
	}
	return s.service.Delete(ctx, s.key(name))
}

func (s *credentialStore) ConfiguredMethod(ctx context.Context, name string) (string, error) {
	described, err := s.service.Describe(ctx, s.key(name))
	if errors.Is(err, credential.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return described.Method, nil
}

func (s *credentialStore) ReadSecret(ctx context.Context, id string, role creds.SecretRole) ([]byte, error) {
	name, err := credentialName(id)
	if err != nil {
		return nil, err
	}
	key := s.key(name)
	switch role {
	case creds.SecretRoleAccessToken:
		token, err := s.service.AccessToken(ctx, key)
		if err != nil {
			return nil, storeError(err)
		}
		return creds.AccessToken{Token: token.AccessToken, Type: token.TokenType, ExpiresAt: token.Expiry}.Marshal(), nil
	case creds.SecretRoleRefreshToken:
		return json.Marshal(refreshHandle{InstalledParticleID: s.owner.ID, Name: name})
	}
	value, err := s.service.Secret(ctx, key, credential.SecretRole(role))
	if errors.Is(err, credential.ErrNotFound) {
		return nil, creds.ErrSecretNotSet
	}
	return value, err
}

func (s *credentialStore) WriteSecrets(ctx context.Context, id string, secrets ...creds.Secret) error {
	name, err := credentialName(id)
	if err != nil {
		return err
	}
	described, err := s.service.Describe(ctx, s.key(name))
	if err != nil {
		return storeError(err)
	}
	written := map[credential.SecretRole][]byte{}
	for _, secret := range secrets {
		switch secret.Role {
		case creds.SecretRoleAccessToken, creds.SecretRoleRefreshToken:
			// What the refresher returned, which the service already stored.
		default:
			written[credential.SecretRole(secret.Role)] = secret.Value
		}
	}
	if len(written) == 0 {
		return nil
	}
	return s.service.Put(ctx, s.key(name), &credential.Credential{
		Method:   described.Method,
		Metadata: described.Metadata,
		OAuth:    described.OAuth,
		Secrets:  written,
	})
}

func (s *credentialStore) DeleteSecret(context.Context, string, creds.SecretRole) error {
	return errors.New("a particle credential's secrets are replaced, not deleted one by one")
}

// refreshHandle is what the particle runtime gets for a refresh token: the
// credential the refresh is for.
type refreshHandle struct {
	InstalledParticleID string `json:"installed_particle_id"`
	Name                string `json:"name"`
}

// credentialRefresher renews a particle's OAuth token when the particle asks,
// usually because a server refused the one it had. It renews the tokens of
// installedID only, unless anyInstall is set: the runtime of this process
// hands it only refresh tokens credentialStore gave out.
type credentialRefresher struct {
	service     credential.Service
	installedID ID
	anyInstall  bool
}

var _ creds.OAuthRefresher = (*credentialRefresher)(nil)

// NewInstallCredentialRefresher renews the OAuth tokens of the credentials of
// the installed particle installedID, kept by service. It refuses a refresh
// token of another install's.
func NewInstallCredentialRefresher(service credential.Service, installedID ID) creds.OAuthRefresher {
	return &credentialRefresher{service: service, installedID: installedID}
}

func (r *credentialRefresher) Refresh(ctx context.Context, req creds.RefreshRequest) (creds.RefreshResponse, error) {
	var handle refreshHandle
	if err := json.Unmarshal(req.RefreshToken, &handle); err != nil {
		return creds.RefreshResponse{}, fmt.Errorf("read the refresh handle: %w", err)
	}
	if !r.anyInstall && handle.InstalledParticleID != string(r.installedID) {
		return creds.RefreshResponse{}, fmt.Errorf("the refresh token is installed particle %s's, not %s's", handle.InstalledParticleID, r.installedID)
	}
	key := credential.Key{
		Owner: credential.Owner{Kind: CredentialOwnerKind, ID: handle.InstalledParticleID},
		Name:  handle.Name,
	}
	current, err := r.service.AccessToken(ctx, key)
	if err != nil {
		return creds.RefreshResponse{}, err
	}
	if err := r.service.Rejected(ctx, key, current.AccessToken); err != nil {
		return creds.RefreshResponse{}, err
	}
	renewed, err := r.service.AccessToken(ctx, key)
	if err != nil {
		return creds.RefreshResponse{}, err
	}
	return creds.RefreshResponse{
		AccessToken: []byte(renewed.AccessToken),
		ExpiresAt:   renewed.Expiry,
		TokenType:   renewed.TokenType,
	}, nil
}

// storeError maps the service's errors to the library's.
func storeError(err error) error {
	if errors.Is(err, credential.ErrNotFound) {
		return creds.ErrNotFound
	}
	return err
}

// metadataEnvelope is how a particle credential's metadata is stored: the
// kind says which of the library's metadata types the body is.
type metadataEnvelope struct {
	Kind creds.Kind      `json:"kind"`
	Body json.RawMessage `json:"body"`
}

// toCredential converts what the library stores into a credential.
func toCredential(method string, meta creds.Metadata, secrets []creds.Secret) (*credential.Credential, error) {
	envelope, err := EncodeCredentialMetadata(meta)
	if err != nil {
		return nil, err
	}
	stored := &credential.Credential{
		Method:   method,
		Metadata: envelope,
		Secrets:  map[credential.SecretRole][]byte{},
	}

	oauthMeta, isOAuth := meta.(creds.OAuth2Meta)
	if isOAuth {
		grant := credential.GrantTypeAuthorizationCode
		if oauthMeta.Flow == OAuth2FlowClientCredentials {
			grant = credential.GrantTypeClientCredentials
		}
		stored.OAuth = &credential.OAuth{
			Grant:    grant,
			TokenURL: oauthMeta.TokenURL,
			ClientID: oauthMeta.ClientID,
			Scopes:   oauthMeta.Scopes,
		}
	}
	for _, secret := range secrets {
		if secret.Role == "" {
			return nil, errors.New("a particle credential secret needs a role")
		}
		switch {
		case isOAuth && secret.Role == creds.SecretRoleAccessToken:
			bundle, err := creds.UnmarshalAccessToken(secret.Value)
			if err != nil {
				return nil, err
			}
			if stored.Token == nil {
				stored.Token = &oauth2.Token{}
			}
			stored.Token.AccessToken = bundle.Token
			stored.Token.TokenType = bundle.Type
			stored.Token.Expiry = bundle.ExpiresAt
		case isOAuth && secret.Role == creds.SecretRoleRefreshToken:
			if stored.Token == nil {
				stored.Token = &oauth2.Token{}
			}
			stored.Token.RefreshToken = string(secret.Value)
		default:
			stored.Secrets[credential.SecretRole(secret.Role)] = secret.Value
		}
	}
	return stored, nil
}

func toDescriptor(described *credential.Description) (creds.Descriptor, error) {
	meta, err := DecodeCredentialMetadata(described.Metadata)
	if err != nil {
		return creds.Descriptor{}, fmt.Errorf("read the metadata of credential %s: %w", described.Key.Name, err)
	}
	return creds.Descriptor{
		ID:     credentialID(described.Key.Name),
		Name:   described.Key.Name,
		Method: described.Method,
		Meta:   meta,
	}, nil
}

// EncodeCredentialMetadata writes a particle credential's metadata as it is
// stored, which DecodeCredentialMetadata reads.
func EncodeCredentialMetadata(meta creds.Metadata) ([]byte, error) {
	body, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	return json.Marshal(metadataEnvelope{Kind: meta.Kind(), Body: body})
}

// DecodeCredentialMetadata reads a particle credential's stored metadata.
func DecodeCredentialMetadata(data []byte) (creds.Metadata, error) {
	var envelope metadataEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	var meta creds.Metadata
	var err error
	switch envelope.Kind {
	case creds.KindBasic:
		meta, err = decodeMetadataBody[creds.BasicMeta](envelope.Body)
	case creds.KindAPIKey:
		meta, err = decodeMetadataBody[creds.APIKeyMeta](envelope.Body)
	case creds.KindSigningKey:
		meta, err = decodeMetadataBody[creds.SigningKeyMeta](envelope.Body)
	case creds.KindRaw:
		meta, err = decodeMetadataBody[creds.RawMeta](envelope.Body)
	case creds.KindOAuth2:
		meta, err = decodeMetadataBody[creds.OAuth2Meta](envelope.Body)
	default:
		return nil, fmt.Errorf("unknown metadata kind %q", envelope.Kind)
	}
	return meta, err
}

func decodeMetadataBody[M creds.Metadata](body json.RawMessage) (creds.Metadata, error) {
	var meta M
	if err := json.Unmarshal(body, &meta); err != nil {
		return nil, err
	}
	return meta, nil
}
