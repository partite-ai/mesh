package oauth

import (
	"context"
	"fmt"
	"net/http"

	"golang.org/x/oauth2"
)

// CompleteAuthorizationCodeExchange performs the OAuth 2.0 authorization-code
// token exchange for a pending Exchange identified by `state`, and stashes
// the resulting token on the exchange via store.Complete (or store.Fail if
// the provider returned an error).
//
// Used by both the HTTP callback handler (`/oauth/callback` route) and any
// other caller that has the code + state values from a provider redirect.
// httpClient makes the token request.
func CompleteAuthorizationCodeExchange(
	ctx context.Context,
	httpClient *http.Client,
	store ExchangeStore,
	code, state, errText, errorDescription, iss string,
) error {
	exch, err := store.Get(ctx, state)
	if err != nil {
		return fmt.Errorf("get exchange: %w", err)
	}

	// RFC 9207: the issuer has to be checked before anything in the response is
	// acted on, including an error response.
	if err := validateIssuer(exch, iss); err != nil {
		if failErr := store.Fail(ctx, state, "authorization response came from an unexpected issuer"); failErr != nil {
			return fmt.Errorf("%w (and failed to record it: %v)", err, failErr)
		}
		return err
	}

	if errText != "" {
		// The description is optional; without one, the error code says what
		// went wrong.
		message := errorDescription
		if message == "" {
			message = errText
		}
		return store.Fail(ctx, state, message)
	}

	cfg := oauth2.Config{
		ClientID:     exch.ClientID,
		ClientSecret: exch.ClientSecret,
		RedirectURL:  exch.RedirectURL,
		Endpoint: oauth2.Endpoint{
			TokenURL:  exch.TokenURL,
			AuthStyle: TokenEndpointAuthStyle(exch.TokenEndpointAuthMethod),
		},
	}

	opts := []oauth2.AuthCodeOption{oauth2.VerifierOption(exch.CodeVerifier)}
	if exch.Resource != "" {
		// RFC 8707 requires the resource on the token request as well as the
		// authorization request.
		opts = append(opts, oauth2.SetAuthURLParam("resource", exch.Resource))
	}

	token, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, httpClient), code, opts...)
	if err != nil {
		err = WithoutResponseBody(err)
		// Record the failure so a client polling the exchange sees it
		// instead of waiting until the exchange expires.
		if failErr := store.Fail(ctx, state, fmt.Sprintf("token exchange failed: %v", err)); failErr != nil {
			return fmt.Errorf("exchange code for token: %w (and failed to record it: %v)", err, failErr)
		}
		return fmt.Errorf("exchange code for token: %w", err)
	}
	return store.Complete(ctx, state, token)
}

// validateIssuer applies RFC 9207 section 2.4. A present iss is always compared
// against the recorded issuer; an absent one is only an error when the
// authorization server advertised that it sends the parameter.
func validateIssuer(exch *Exchange, iss string) error {
	if exch.Issuer == "" {
		// Nothing authentic to compare against.
		return nil
	}
	if iss == "" {
		if exch.IssParameterSupported {
			return fmt.Errorf("authorization response omitted iss but %s advertises it", exch.Issuer)
		}
		return nil
	}
	// Simple string comparison per RFC 3986 section 6.2.1: no normalization.
	if iss != exch.Issuer {
		return fmt.Errorf("authorization response iss %q does not match expected issuer %q", iss, exch.Issuer)
	}
	return nil
}
