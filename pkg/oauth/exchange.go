// Package oauth contains OAuth 2.0 building blocks shared across mesh's
// auth-using subsystems (currently MCP connection auth and particle install
// credentials).
//
// The package owns the exchange state model — Exchange + ExchangeStore +
// ClientInfo — plus the in-memory ExchangeStore implementation, the
// authorization-code completion function, and the HTTP callback handler.
//
// Subsystem-specific bits (DCR for MCP, manifest-driven URL discovery for
// particles, RFC 8628 device flow) live in their respective packages and
// wrap these primitives.
package oauth

import (
	"context"
	"time"

	"github.com/partite-ai/optional"
	"golang.org/x/oauth2"
)

// ClientInfo identifies an OAuth 2.0 client and the endpoints needed to
// drive refresh on its behalf. Returned from ExchangeStore.Consume once an
// exchange completes; persisted by callers as the credential record.
type ClientInfo struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string

	// TokenEndpointAuthMethod is how the authorization server said it accepts
	// client credentials at its token endpoint. Empty means auto-detect.
	TokenEndpointAuthMethod string

	// Expiry is set when the client was created via Dynamic Client
	// Registration (RFC 7591) with a server-supplied expiry. Empty for
	// user-supplied clients (most particle flows).
	Expiry optional.Optional[time.Time]
}

// Exchange captures the state needed to complete an authorization-code
// exchange when the provider redirects back. Stored at flow start, consumed
// at callback time.
type Exchange struct {
	CodeVerifier string
	TokenURL     string
	ClientID     string
	ClientSecret string
	ClientExpiry optional.Optional[time.Time]
	Scopes       []string

	// Issuer is the authorization server's issuer identifier, taken from its
	// validated metadata. When set, the `iss` parameter on the redirect is
	// checked against it before the code is redeemed (RFC 9207). Empty skips
	// the check, which is what flows that never discovered an issuer get.
	Issuer string

	// IssParameterSupported mirrors the authorization server's
	// authorization_response_iss_parameter_supported metadata. When true, a
	// redirect that omits `iss` is rejected.
	IssParameterSupported bool

	// Resource is the canonical URI of the protected resource (RFC 8707). When
	// set it is sent as the `resource` parameter on the token request, matching
	// the authorization request.
	Resource string

	// TokenEndpointAuthMethod is the method the authorization server advertised
	// for its token endpoint. Sending credentials the way the server said it
	// accepts them avoids the probe-and-retry that auto-detection costs, and the
	// outright failure it causes on a server that accepts only one form.
	TokenEndpointAuthMethod string

	RedirectURL string
}

// An ExchangeState is how far an exchange has got.
type ExchangeState int

const (
	// ExchangePending is an exchange the user has not finished.
	ExchangePending ExchangeState = iota
	// ExchangeCompleted is an exchange that got a token.
	ExchangeCompleted
	// ExchangeFailed is an exchange that was refused or could not get a token.
	// Its failure message may be empty.
	ExchangeFailed
)

// ExchangeStore is mesh's pending-OAuth-exchange registry. Implementations
// must be safe for concurrent use.
//
// Lifecycle of one exchange:
//
//	id := store.Store(exchange)          // user starts flow
//	... (provider redirects to callback) ...
//	store.Complete(id, token)            // or store.Fail(id, message)
//	clientInfo, token := store.Consume(id) // caller takes the result
type ExchangeStore interface {
	// Store registers a new pending exchange. Returns the opaque ID that
	// the caller embeds as `state` in the authorization URL.
	Store(ctx context.Context, exch *Exchange) (string, error)

	// Get returns the stored exchange so the callback handler can use its
	// stashed TokenURL/ClientID/CodeVerifier to perform the token call.
	Get(ctx context.Context, exchangeID string) (*Exchange, error)

	// Fail marks an exchange as failed. Reads by Status/Consume will see
	// the failure message.
	Fail(ctx context.Context, exchangeID string, message string) error

	// Complete attaches the result of a successful token exchange.
	Complete(ctx context.Context, exchangeID string, token *oauth2.Token) error

	// Status reports how far the exchange has got, and why it failed when it
	// did.
	Status(ctx context.Context, exchangeID string) (state ExchangeState, failure string, err error)

	// Consume returns the client info + token for a successfully completed
	// exchange and removes it from the store. Errors when not completed or
	// when the exchange failed.
	Consume(ctx context.Context, exchangeID string) (*ClientInfo, *oauth2.Token, error)

	// Peek returns the same as Consume but leaves the exchange in place, so a
	// caller can test what the exchange produced before committing to store it.
	Peek(ctx context.Context, exchangeID string) (*ClientInfo, *oauth2.Token, error)

	// ExchangeLifetime is how long the store keeps an exchange after Store.
	ExchangeLifetime() time.Duration
}
