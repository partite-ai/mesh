package mcp

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/oauth2"
)

func NewOAuthAuthorizationCodeClient(
	clientStore OAuthClientInfoStore,
	tokenStore OAuthTokenStore,
	roundTripper http.RoundTripper,
) *http.Client {
	var mu sync.Mutex
	var cachedToken *oauth2.Token
	client := &http.Client{
		Transport: &oauthTransport{
			roundTripper: roundTripper,
			tokenProvider: func(ctx context.Context) (*oauth2.Token, error) {
				mu.Lock()
				defer mu.Unlock()

				if cachedToken != nil && cachedToken.Valid() {
					return cachedToken, nil
				}

				currentToken, err := tokenStore.GetOAuthToken(ctx)
				if err != nil {
					return nil, fmt.Errorf("failed to get OAuth token: %w", err)
				}

				if !currentToken.Valid() {
					currentToken, err = refreshToken(ctx, clientStore, currentToken)
					if err != nil {
						return nil, fmt.Errorf("failed to refresh OAuth token: %w", err)
					}

					err = tokenStore.StoreOAuthToken(ctx, currentToken)
					if err != nil {
						return nil, fmt.Errorf("failed to store refreshed OAuth token: %w", err)
					}
				}
				cachedToken = currentToken
				return currentToken, nil
			},
		},
	}

	return client
}

func refreshToken(ctx context.Context, clientStore OAuthClientInfoStore, token *oauth2.Token) (*oauth2.Token, error) {
	clientInfo, err := clientStore.GetOAuthClientInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get OAuth client credentials: %w", err)
	}

	config := &oauth2.Config{
		ClientID:     clientInfo.ClientID,
		ClientSecret: clientInfo.ClientSecret,
		Endpoint: oauth2.Endpoint{
			TokenURL: clientInfo.TokenURL,
		},
		Scopes: clientInfo.Scopes,
	}

	return config.TokenSource(ctx, &oauth2.Token{
		RefreshToken: token.RefreshToken,
	}).Token()
}
