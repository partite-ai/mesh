// Package credential keeps the secrets mesh uses to reach other systems. It
// stores them sealed, and it keeps OAuth access tokens current, so nothing
// else ever sees a refresh token. It also keeps signing key sets, giving them
// new keys on a schedule.
//
// A credential belongs to an owner, such as one MCP connection, and has a name
// that is unique for that owner.
package credential

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"golang.org/x/oauth2"
)

// OwnerKind is the kind of thing that owns a credential. Each kind of owner
// declares its own.
type OwnerKind string

// Owner is the thing a credential belongs to. ID is the owner's external id.
type Owner struct {
	Kind OwnerKind
	ID   string
}

// Key identifies one credential.
type Key struct {
	Owner Owner
	Name  string
}

// SecretRole names one secret of a credential.
type SecretRole string

const (
	SecretRolePassword     SecretRole = "password"
	SecretRoleClientSecret SecretRole = "client_secret"
	SecretRoleRefreshToken SecretRole = "refresh_token"
	SecretRoleAccessToken  SecretRole = "access_token"
	SecretRoleKey          SecretRole = "key"
	SecretRoleValue        SecretRole = "value"
)

// GrantType is how a credential's access token is renewed.
type GrantType string

const (
	// GrantTypeAuthorizationCode renews with the refresh token the
	// authorization gave.
	GrantTypeAuthorizationCode GrantType = "authorization_code"
	// GrantTypeClientCredentials mints a new token with the client's own
	// credentials.
	GrantTypeClientCredentials GrantType = "client_credentials"
)

// OAuth is how to renew a credential's access token. The client secret, if
// there is one, is the credential's SecretRoleClientSecret.
type OAuth struct {
	Grant    GrantType `json:"grant"`
	TokenURL string    `json:"token_url"`
	ClientID string    `json:"client_id"`
	Scopes   []string  `json:"scopes,omitempty"`
	// TokenEndpointAuthMethod is how the token endpoint takes the client's
	// credentials, as the authorization server advertised it. Empty means
	// detect it.
	TokenEndpointAuthMethod string `json:"token_endpoint_auth_method,omitempty"`
	// ClientExpiry is when a registered client stops being valid, if the
	// authorization server said.
	ClientExpiry time.Time `json:"client_expiry,omitzero"`
}

// Credential is what Put stores.
type Credential struct {
	// Method is the owner's name for how the credential authenticates, such
	// as "basic". Changing it removes every secret Put is not given.
	Method string
	// Metadata is the owner's description of the credential. It must not hold
	// anything secret.
	Metadata json.RawMessage
	// OAuth is set for a credential whose access token this package keeps
	// current.
	OAuth *OAuth
	// Token is the token an OAuth authorization gave. Put stores its access
	// and refresh tokens.
	Token   *oauth2.Token
	Secrets map[SecretRole][]byte
}

// Description is a stored credential without its secrets.
type Description struct {
	Key      Key
	Method   string
	Metadata json.RawMessage
	OAuth    *OAuth
	// Roles are the secrets that are set.
	Roles []SecretRole
}

// HasSecret reports whether the credential has a secret in role.
func (d *Description) HasSecret(role SecretRole) bool {
	for _, r := range d.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// ErrNotFound is returned for a credential, or a secret of one, that is not
// stored.
var ErrNotFound = errors.New("credential not found")

// ErrReauthorize is returned when an OAuth credential can no longer get an
// access token: its grant was refused or it has none. Someone has to
// authorize it again.
var ErrReauthorize = errors.New("the credential has to be authorized again")

// ErrChangedDuringRenewal is returned by a Store's Renew when the credential
// was replaced while renew ran, and what replaced it has no current access
// token. The renewal can start again from what replaced it.
var ErrChangedDuringRenewal = errors.New("the credential changed while its access token was renewed")

// ErrReadOnly is returned by a Service that cannot change credentials.
var ErrReadOnly = errors.New("credentials cannot be changed here")

// Service gives out credentials and keeps their access tokens current.
type Service interface {
	Describe(ctx context.Context, key Key) (*Description, error)
	List(ctx context.Context, owner Owner) ([]*Description, error)
	// Secret returns one secret. It never returns the access token; use
	// AccessToken.
	Secret(ctx context.Context, key Key, role SecretRole) ([]byte, error)
	// AccessToken returns an access token that is valid for a while yet,
	// renewing it first if it is not.
	AccessToken(ctx context.Context, key Key) (*oauth2.Token, error)
	// Rejected reports that a server refused accessToken, so the next
	// AccessToken renews it. A token that is no longer the stored one is
	// ignored.
	Rejected(ctx context.Context, key Key, accessToken string) error
	Put(ctx context.Context, key Key, credential *Credential) error
	Delete(ctx context.Context, key Key) error
	DeleteOwner(ctx context.Context, owner Owner) error

	// SigningKeys returns a signing key set.
	SigningKeys(ctx context.Context, key Key) (*SigningKeys, error)
	// CreateSigningKeys stores a new signing key set with its first key.
	CreateSigningKeys(ctx context.Context, key Key, rotation SigningKeyRotation) error
	// RotateSigningKeys gives a signing key set a new current key. The key it
	// replaces keeps checking for the rotation's CheckFor, unless
	// dropPrevious is set, in which case tokens it signed stop working at
	// once.
	RotateSigningKeys(ctx context.Context, key Key, dropPrevious bool) error
	// RefreshSigningKeys gives a signing key set a new key when its current
	// key has signed for the rotation's SignFor, and drops replaced keys past
	// CheckFor. It is called on a schedule.
	RefreshSigningKeys(ctx context.Context, key Key) error
	// ListSigningKeySets returns the key of every signing key set.
	ListSigningKeySets(ctx context.Context) ([]Key, error)
}

// Store keeps credentials. It never calls another system.
//
// Put, Delete and DeleteOwner run in the transaction of their context when
// the store's database has one open, so they commit with the caller's
// change. Renew and ForgetAccessToken are each their own unit of work.
type Store interface {
	Describe(ctx context.Context, key Key) (*Description, error)
	List(ctx context.Context, owner Owner) ([]*Description, error)
	Secret(ctx context.Context, key Key, role SecretRole) ([]byte, error)
	// AccessToken returns the stored access token, without its refresh
	// token, or nil when there is none.
	AccessToken(ctx context.Context, key Key) (*oauth2.Token, error)
	// Renew calls renew with what the store holds for renewing a credential's
	// access token, and stores the token renew returns. renew returns nil to
	// keep the stored token. Renew returns the token stored when it is done.
	//
	// When the credential's grant or refresh token changed while renew ran,
	// the credential was replaced, and the token renew returned is not
	// stored. Renew then returns the replacement's access token if it is
	// current, and ErrChangedDuringRenewal if not.
	//
	// A store whose storage other processes share keeps their renewals of
	// one credential from overlapping, so a renewal sees the token the one
	// before it stored.
	Renew(ctx context.Context, key Key, renew func(ctx context.Context, current *Renewal) (*oauth2.Token, error)) (*oauth2.Token, error)
	// ForgetAccessToken removes the stored access token if it is accessToken.
	ForgetAccessToken(ctx context.Context, key Key, accessToken string) error
	Put(ctx context.Context, key Key, credential *Credential) error
	Delete(ctx context.Context, key Key) error
	DeleteOwner(ctx context.Context, owner Owner) error

	// Read returns a credential with every secret but its access token.
	Read(ctx context.Context, key Key) (*Stored, error)
	// Update calls change with the credential as stored, and stores what
	// change returns in its place: a secret change leaves out is removed.
	// change returns nil to keep the credential as it is. Update runs in the
	// transaction of its context when the store's database has one open.
	//
	// A store whose storage other processes share keeps their updates of one
	// credential from overlapping, so an update sees what the one before it
	// stored.
	Update(ctx context.Context, key Key, change func(current *Stored) (*Credential, error)) error
	// FindKeys returns the key of every credential whose method is method.
	FindKeys(ctx context.Context, method string) ([]Key, error)
}

// Stored is a credential with its secrets, other than its access token.
type Stored struct {
	Method   string
	Metadata json.RawMessage
	Secrets  map[SecretRole][]byte
}

// Renewal is what renewing a credential's access token needs.
type Renewal struct {
	// OAuth is nil for a credential with no OAuth grant.
	OAuth *OAuth
	// Token is the stored access token, without its refresh token, or nil when
	// there is none.
	Token        *oauth2.Token
	ClientSecret []byte
	RefreshToken []byte
}

// Sealer encrypts secrets before they are stored. It must be safe for
// concurrent use.
type Sealer interface {
	Seal(plaintext []byte) ([]byte, error)
	Open(ciphertext []byte) ([]byte, error)
}

// tokenRenewMargin is how long an access token must still be valid to be
// handed out without renewing it. It is more than the 30 seconds before
// expiry at which the particle runtime renews a token itself.
const tokenRenewMargin = time.Minute

// renewsStored reports whether a renewal that read current renews what is
// stored now: the same grant and the same refresh token.
func renewsStored(current, stored *Renewal) bool {
	return bytes.Equal(current.RefreshToken, stored.RefreshToken) && reflect.DeepEqual(current.OAuth, stored.OAuth)
}

// replacedDuringRenewal is what Renew returns when the credential was replaced
// while it ran: the replacement's access token if it is current.
func replacedDuringRenewal(stored *Renewal) (*oauth2.Token, error) {
	if stored.Token != nil && tokenIsCurrent(stored.Token.Expiry, time.Now()) {
		return stored.Token, nil
	}
	return nil, ErrChangedDuringRenewal
}

// tokenIsCurrent reports whether an access token that expires at expiry can be
// handed out at now. A token with no expiry is current until a server refuses
// it.
func tokenIsCurrent(expiry time.Time, now time.Time) bool {
	return expiry.IsZero() || expiry.After(now.Add(tokenRenewMargin))
}
