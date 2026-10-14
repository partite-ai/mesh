package credential

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/partite-ai/mesh/pkg/oauth"
)

// renewTimeout bounds one call to a token endpoint.
const renewTimeout = 30 * time.Second

// renewToken gets a new access token under grant. An authorization code grant
// uses refreshToken; a client credentials grant mints a new token. A grant the
// authorization server refuses returns an error that wraps ErrReauthorize.
func renewToken(ctx context.Context, httpClient *http.Client, grant *OAuth, clientSecret, refreshToken string) (*oauth2.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	if httpClient != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)
	}

	var token *oauth2.Token
	var err error
	switch grant.Grant {
	case GrantTypeAuthorizationCode:
		if refreshToken == "" {
			return nil, fmt.Errorf("no refresh token: %w", ErrReauthorize)
		}
		config := &oauth2.Config{
			ClientID:     grant.ClientID,
			ClientSecret: clientSecret,
			Endpoint: oauth2.Endpoint{
				TokenURL:  grant.TokenURL,
				AuthStyle: oauth.TokenEndpointAuthStyle(grant.TokenEndpointAuthMethod),
			},
			Scopes: grant.Scopes,
		}
		token, err = config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
	case GrantTypeClientCredentials:
		config := &clientcredentials.Config{
			ClientID:     grant.ClientID,
			ClientSecret: clientSecret,
			TokenURL:     grant.TokenURL,
			Scopes:       grant.Scopes,
			AuthStyle:    oauth.TokenEndpointAuthStyle(grant.TokenEndpointAuthMethod),
		}
		token, err = config.Token(ctx)
	default:
		return nil, fmt.Errorf("unknown OAuth grant %q", grant.Grant)
	}
	if err != nil {
		if grantRefused(err) {
			return nil, fmt.Errorf("%w: %w", ErrReauthorize, err)
		}
		return nil, err
	}
	return token, nil
}

// grantRefused reports whether a token endpoint said the grant or the client
// is no good, rather than failing for a reason that may pass.
func grantRefused(err error) bool {
	var rerr *oauth2.RetrieveError
	if !errors.As(err, &rerr) {
		return false
	}
	switch rerr.ErrorCode {
	case "invalid_grant", "invalid_client", "unauthorized_client":
		return true
	}
	return rerr.Response != nil && (rerr.Response.StatusCode == http.StatusUnauthorized || rerr.Response.StatusCode == http.StatusForbidden)
}
