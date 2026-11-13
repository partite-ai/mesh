// Package accesspoint serves meshes to callers who sign in with a JWT token
// retrieved through OAuth or an externally generated JWT rather than an API key.
// An access point names the meshes and routes its callers may use and the
// issuers whose tokens it accepts. Mesh checks the token; it does not decide who
// callers are.
package accesspoint

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
)

// ErrNotFound reports an access point that does not exist.
var ErrNotFound = errors.New("access point not found")

// ErrInvalidClient reports a client ID and secret that do not sign in.
var ErrInvalidClient = errors.New("invalid client")

// AccessPoint is what a request through an access point needs: who may call
// and where they get tokens.
type AccessPoint struct {
	ID   string
	Tags []*common.Tag

	Issuers []Issuer

	// AuthorizationServerURL is advertised to MCP clients as where to log in.
	// It is empty when none is set.
	AuthorizationServerURL string

	// IssuesTokens is whether the access point issues tokens to clients that
	// sign in with a secret. Those tokens are checked like any trusted
	// issuer's, with the access point's own signing keys.
	IssuesTokens bool
}

// Issuer is an issuer whose tokens an access point accepts. Exactly one of
// JwksURL, JWKS and SigningKeys is set.
type Issuer struct {
	Issuer string

	// Audience must be in a token's aud. When it is empty, aud is not checked.
	Audience string

	JwksURL string
	JWKS    json.RawMessage
	// SigningKeys names keys in the credential service, for the tokens the
	// access point issues itself.
	SigningKeys *credential.Key
}

// Client is a client of an access point that signed in with its client ID and
// a secret, and what the token it gets carries.
type Client struct {
	AccessPointID string
	ClientID      string

	// Claims are copied into every token the client gets.
	Claims map[string]any

	// TokenLifetime is how long the token lasts.
	TokenLifetime time.Duration

	// RedirectURIs are where the authorization endpoint may send the client
	// back to with a code. A client with none can't use the authorization
	// code flow.
	RedirectURIs []string
}

// Executor runs fn in the context an access point belongs to.
type Executor func(ctx context.Context, fn func(ctx context.Context, accessPoint *AccessPoint))

// ClientExecutor runs fn in the context a client's access point belongs to.
type ClientExecutor func(ctx context.Context, fn func(ctx context.Context, client *Client))

// Resolver finds access points and the clients that sign in to them, from
// wherever the configuration is kept.
type Resolver interface {
	// ResolveAccessPoint returns ErrNotFound for an access point that does
	// not exist.
	ResolveAccessPoint(ctx context.Context, id string) (Executor, error)
	// ResolveClient returns ErrInvalidClient for a client ID and secret that
	// do not sign in to the access point.
	ResolveClient(ctx context.Context, accessPointID, clientID, secret string) (ClientExecutor, error)
	// ResolveClientForAuthorization returns a client by its ID alone, with
	// no secret, or ErrInvalidClient for one that does not exist. It is only
	// for the authorization endpoint, which gives out codes that are worth
	// nothing without the client's secret, never tokens.
	ResolveClientForAuthorization(ctx context.Context, accessPointID, clientID string) (ClientExecutor, error)
}

// CredentialOwnerKind owns access points' signing keys in the credential
// service.
const CredentialOwnerKind credential.OwnerKind = "access_point"

// SigningKeysKey names an access point's signing keys in the credential
// service.
func SigningKeysKey(accessPointID string) credential.Key {
	return credential.Key{
		Owner: credential.Owner{Kind: CredentialOwnerKind, ID: accessPointID},
		Name:  "signing_keys",
	}
}

// SigningKeyRotation is when an access point's signing keys get a new key. A
// replaced key checks for the longest a client token may last, so every token
// it signed expires before the key is deleted.
var SigningKeyRotation = credential.SigningKeyRotation{
	SignFor:  365 * 24 * time.Hour,
	CheckFor: MaxClientTokenLifetime,
}

// MaxClientTokenLifetime is the longest a token issued to a client may last.
const MaxClientTokenLifetime = 24 * time.Hour

// MinClientTokenLifetime is the shortest a token issued to a client may last.
const MinClientTokenLifetime = 5 * time.Minute

// DefaultClientTokenLifetime is how long a token issued to a client lasts when
// the access point sets nothing else.
const DefaultClientTokenLifetime = time.Hour
