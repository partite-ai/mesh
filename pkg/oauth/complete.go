package oauth

import (
	"context"
	"fmt"

	"golang.org/x/oauth2"
)

// CompleteAuthorizationCodeExchange performs the OAuth 2.0 authorization-code
// token exchange for a pending Exchange identified by `state`, and stashes
// the resulting token on the exchange via store.Complete (or store.Fail if
// the provider returned an error).
//
// Used by both the HTTP callback handler (`/oauth/callback` route) and any
// other caller that has the code + state values from a provider redirect.
func CompleteAuthorizationCodeExchange(
	ctx context.Context,
	store ExchangeStore,
	code, state, errText, errorDescription string,
) error {
	if errText != "" {
		return store.Fail(ctx, state, errorDescription)
	}

	exch, err := store.Get(ctx, state)
	if err != nil {
		return fmt.Errorf("get exchange: %w", err)
	}

	cfg := oauth2.Config{
		ClientID:     exch.ClientID,
		ClientSecret: exch.ClientSecret,
		Endpoint:     oauth2.Endpoint{TokenURL: exch.TokenURL},
	}

	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(exch.CodeVerifier))
	if err != nil {
		return fmt.Errorf("exchange code for token: %w", err)
	}
	return store.Complete(ctx, state, token)
}
