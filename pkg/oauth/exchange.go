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
}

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

	// Status reports whether the exchange is done and any failure message.
	Status(ctx context.Context, exchangeID string) (done bool, errMessage string, err error)

	// Consume returns the client info + token for a successfully completed
	// exchange and removes it from the store. Errors when not completed or
	// when the exchange failed.
	Consume(ctx context.Context, exchangeID string) (*ClientInfo, *oauth2.Token, error)
}
