package credential

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"
)

// renewalTimeout bounds one renewal of an access token, including a renewal
// started again because the credential was replaced while it ran.
const renewalTimeout = time.Minute

// maxRenewalAttempts is how many times a renewal is started when the
// credential keeps being replaced while it runs.
const maxRenewalAttempts = 3

// StoreService is the Service over a Store.
type StoreService struct {
	store      Store
	httpClient *http.Client
	renewals   singleflight.Group
}

var _ Service = (*StoreService)(nil)

// NewStoreService returns a Service over store. Token endpoints are called
// with httpClient.
func NewStoreService(store Store, httpClient *http.Client) *StoreService {
	return &StoreService{store: store, httpClient: httpClient}
}

func (s *StoreService) Describe(ctx context.Context, key Key) (*Description, error) {
	return s.store.Describe(ctx, key)
}

func (s *StoreService) List(ctx context.Context, owner Owner) ([]*Description, error) {
	return s.store.List(ctx, owner)
}

func (s *StoreService) Secret(ctx context.Context, key Key, role SecretRole) ([]byte, error) {
	switch role {
	case SecretRoleAccessToken:
		return nil, errors.New("an access token is read with AccessToken")
	case SecretRoleRefreshToken:
		return nil, errors.New("a refresh token is never read; it only renews the access token")
	}
	return s.store.Secret(ctx, key, role)
}

func (s *StoreService) AccessToken(ctx context.Context, key Key) (*oauth2.Token, error) {
	stored, err := s.store.AccessToken(ctx, key)
	if err != nil {
		return nil, err
	}
	if stored != nil && tokenIsCurrent(stored.Expiry, time.Now()) {
		return stored, nil
	}

	// Callers in this process that need the same token wait for one renewal.
	// It runs apart from the caller that started it, so that caller going
	// away neither fails the others nor loses a token the endpoint issued,
	// which can retire the refresh token it was given. Each caller stops
	// waiting when its own context ends.
	renewal := s.renewals.DoChan(fmt.Sprintf("%s\x00%s\x00%s", key.Owner.Kind, key.Owner.ID, key.Name), func() (any, error) {
		renewCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renewalTimeout)
		defer cancel()
		// A credential replaced during a renewal is renewed again from what
		// replaced it.
		var token *oauth2.Token
		var err error
		for range maxRenewalAttempts {
			token, err = s.store.Renew(renewCtx, key, func(ctx context.Context, current *Renewal) (*oauth2.Token, error) {
				return s.renew(ctx, key, current)
			})
			if !errors.Is(err, ErrChangedDuringRenewal) {
				break
			}
		}
		return token, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-renewal:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*oauth2.Token), nil
	}
}

// renew gets a new access token, unless the renewal before this one already
// stored a current one.
func (s *StoreService) renew(ctx context.Context, key Key, current *Renewal) (*oauth2.Token, error) {
	if current.Token != nil && tokenIsCurrent(current.Token.Expiry, time.Now()) {
		return nil, nil
	}
	if current.OAuth == nil {
		return nil, fmt.Errorf("credential %s of %s %s has no OAuth grant", key.Name, key.Owner.Kind, key.Owner.ID)
	}
	return renewToken(ctx, s.httpClient, current.OAuth, string(current.ClientSecret), string(current.RefreshToken))
}

func (s *StoreService) Rejected(ctx context.Context, key Key, accessToken string) error {
	return s.store.ForgetAccessToken(ctx, key, accessToken)
}

func (s *StoreService) Put(ctx context.Context, key Key, credential *Credential) error {
	if credential.Method == "" {
		return errors.New("a credential needs a method")
	}
	if _, ok := credential.Secrets[SecretRoleAccessToken]; ok {
		return errors.New("an access token is stored with Token")
	}
	return s.store.Put(ctx, key, credential)
}

func (s *StoreService) Delete(ctx context.Context, key Key) error {
	return s.store.Delete(ctx, key)
}

func (s *StoreService) DeleteOwner(ctx context.Context, owner Owner) error {
	return s.store.DeleteOwner(ctx, owner)
}

func (s *StoreService) SigningKeys(ctx context.Context, key Key) (*SigningKeys, error) {
	stored, err := s.store.Read(ctx, key)
	if err != nil {
		return nil, err
	}
	return stored.signingKeys()
}

func (s *StoreService) CreateSigningKeys(ctx context.Context, key Key, rotation SigningKeyRotation) error {
	first, err := newSigningKey(time.Now())
	if err != nil {
		return err
	}
	set := &SigningKeys{Rotation: rotation, Keys: []SigningKey{first}}
	cred, err := set.credential()
	if err != nil {
		return err
	}
	return s.store.Put(ctx, key, cred)
}

func (s *StoreService) RotateSigningKeys(ctx context.Context, key Key, dropPrevious bool) error {
	return s.updateSigningKeys(ctx, key, func(set *SigningKeys) (*SigningKeys, error) {
		return set.rotated(time.Now(), dropPrevious)
	})
}

func (s *StoreService) RefreshSigningKeys(ctx context.Context, key Key) error {
	return s.updateSigningKeys(ctx, key, func(set *SigningKeys) (*SigningKeys, error) {
		now := time.Now()
		if !set.due(now) {
			return nil, nil
		}
		return set.refreshed(now)
	})
}

func (s *StoreService) ListSigningKeySets(ctx context.Context) ([]Key, error) {
	return s.store.FindKeys(ctx, MethodSigningKeys)
}

// updateSigningKeys stores what change makes of a signing key set. change
// returns nil to keep the set as it is.
func (s *StoreService) updateSigningKeys(ctx context.Context, key Key, change func(set *SigningKeys) (*SigningKeys, error)) error {
	return s.store.Update(ctx, key, func(current *Stored) (*Credential, error) {
		set, err := current.signingKeys()
		if err != nil {
			return nil, err
		}
		changed, err := change(set)
		if err != nil || changed == nil {
			return nil, err
		}
		return changed.credential()
	})
}
