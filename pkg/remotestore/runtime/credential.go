package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// CredentialService reads credentials from the cloud, which stores them and
// renews their tokens. It cannot change them: they are managed in the cloud.
// Its server URL is the cloud's /remotestore/credentials/.
type CredentialService struct {
	rsc *remoteStoreClient

	mu sync.Mutex
	// tokens are access tokens the cloud handed out, kept for tokenTTL, or
	// until they are about to expire or a server refuses them. A credential
	// replaced or deleted in the cloud is seen once tokenTTL passes.
	tokens   map[credential.Key]cachedToken
	tokenTTL time.Duration
	// signingKeys are signing key sets read from the cloud, kept for
	// signingKeysTTL.
	signingKeys map[credential.Key]cachedSigningKeys
}

// signingKeysTTL bounds how stale a signing key set read from the cloud may
// be. A set gets a new key rarely and a replaced key keeps checking for a
// while, so a minute matters only to a key dropped at once, which lingers
// here that long.
const signingKeysTTL = time.Minute

type cachedToken struct {
	token   *oauth2.Token
	fetched time.Time
}

type cachedSigningKeys struct {
	set     *credential.SigningKeys
	fetched time.Time
}

var _ credential.Service = (*CredentialService)(nil)

// NewCredentialService returns the Service of the cloud at serverURL, reached
// with apiToken. An access token the cloud hands out is kept for at most
// tokenTTL.
func NewCredentialService(serverURL *url.URL, apiToken string, tokenTTL time.Duration) *CredentialService {
	return &CredentialService{
		rsc: &remoteStoreClient{
			baseURL:  serverURL,
			apiToken: apiToken,
		},
		tokens:      map[credential.Key]cachedToken{},
		tokenTTL:    tokenTTL,
		signingKeys: map[credential.Key]cachedSigningKeys{},
	}
}

func credentialOwnerPath(owner credential.Owner) string {
	return fmt.Sprintf("/%s/%s", url.PathEscape(string(owner.Kind)), url.PathEscape(owner.ID))
}

func credentialPath(key credential.Key) string {
	return credentialOwnerPath(key.Owner) + "/" + url.PathEscape(key.Name)
}

func (s *CredentialService) Describe(ctx context.Context, key credential.Key) (*credential.Description, error) {
	var described remotestore.CredentialDescription
	if err := s.rsc.Get(ctx, requestInfo{Path: credentialPath(key), Target: &described}); err != nil {
		return nil, credentialError(err)
	}
	return descriptionFromDTO(&described), nil
}

func (s *CredentialService) List(ctx context.Context, owner credential.Owner) ([]*credential.Description, error) {
	var listed []*remotestore.CredentialDescription
	if err := s.rsc.Get(ctx, requestInfo{Path: credentialOwnerPath(owner), Target: &listed}); err != nil {
		return nil, credentialError(err)
	}
	described := make([]*credential.Description, 0, len(listed))
	for _, d := range listed {
		described = append(described, descriptionFromDTO(d))
	}
	return described, nil
}

func (s *CredentialService) Secret(ctx context.Context, key credential.Key, role credential.SecretRole) ([]byte, error) {
	var secret remotestore.CredentialSecret
	path := credentialPath(key) + "/secrets/" + url.PathEscape(string(role))
	if err := s.rsc.Get(ctx, requestInfo{Path: path, Target: &secret}); err != nil {
		return nil, credentialError(err)
	}
	return secret.Value, nil
}

func (s *CredentialService) AccessToken(ctx context.Context, key credential.Key) (*oauth2.Token, error) {
	s.mu.Lock()
	cached, ok := s.tokens[key]
	s.mu.Unlock()
	if ok && time.Since(cached.fetched) < s.tokenTTL && cached.token.Expiry.After(time.Now().Add(time.Minute)) {
		return cached.token, nil
	}

	var token remotestore.CredentialAccessToken
	if err := s.rsc.Post(ctx, requestInfo{Path: credentialPath(key) + "/access_token", Target: &token}, nil); err != nil {
		return nil, credentialError(err)
	}
	fetched := &oauth2.Token{AccessToken: token.AccessToken, TokenType: token.TokenType, Expiry: token.Expiry}
	// A token with no expiry is asked for again each time, so a renewal in the
	// cloud is seen.
	if !fetched.Expiry.IsZero() {
		s.mu.Lock()
		s.tokens[key] = cachedToken{token: fetched, fetched: time.Now()}
		s.mu.Unlock()
	}
	return fetched, nil
}

func (s *CredentialService) Rejected(ctx context.Context, key credential.Key, accessToken string) error {
	s.mu.Lock()
	if cached, ok := s.tokens[key]; ok && cached.token.AccessToken == accessToken {
		delete(s.tokens, key)
	}
	s.mu.Unlock()
	err := s.rsc.Post(ctx, requestInfo{Path: credentialPath(key) + "/rejected"}, &remotestore.CredentialRejection{AccessToken: accessToken})
	return credentialError(err)
}

func (s *CredentialService) Put(context.Context, credential.Key, *credential.Credential) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) Delete(context.Context, credential.Key) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) DeleteOwner(context.Context, credential.Owner) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) SigningKeys(ctx context.Context, key credential.Key) (*credential.SigningKeys, error) {
	s.mu.Lock()
	cached, ok := s.signingKeys[key]
	s.mu.Unlock()
	if ok && time.Since(cached.fetched) < signingKeysTTL {
		return cached.set, nil
	}

	description, err := s.Describe(ctx, key)
	if err != nil {
		return nil, err
	}
	set, err := credential.ReadSigningKeys(description.Method, description.Metadata, func(role credential.SecretRole) ([]byte, error) {
		return s.Secret(ctx, key, role)
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.signingKeys[key] = cachedSigningKeys{set: set, fetched: time.Now()}
	s.mu.Unlock()
	return set, nil
}

func (s *CredentialService) CreateSigningKeys(context.Context, credential.Key, credential.SigningKeyRotation) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) RotateSigningKeys(context.Context, credential.Key, bool) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) RefreshSigningKeys(context.Context, credential.Key) error {
	return credential.ErrReadOnly
}

func (s *CredentialService) ListSigningKeySets(context.Context) ([]credential.Key, error) {
	return nil, credential.ErrReadOnly
}

// credentialError maps the statuses the cloud answers with to the service's
// errors.
func credentialError(err error) error {
	var serr *statusError
	if !errors.As(err, &serr) {
		return err
	}
	switch serr.code {
	case http.StatusNotFound:
		return credential.ErrNotFound
	case http.StatusConflict:
		return credential.ErrReauthorize
	}
	return err
}

func descriptionFromDTO(d *remotestore.CredentialDescription) *credential.Description {
	roles := make([]credential.SecretRole, 0, len(d.Roles))
	for _, role := range d.Roles {
		roles = append(roles, credential.SecretRole(role))
	}
	return &credential.Description{
		Key: credential.Key{
			Owner: credential.Owner{Kind: credential.OwnerKind(d.OwnerKind), ID: d.OwnerID},
			Name:  d.Name,
		},
		Method:   d.Method,
		Metadata: d.Metadata,
		OAuth:    d.OAuth,
		Roles:    roles,
	}
}
