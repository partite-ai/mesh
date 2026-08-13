package mcp

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/partite-ai/mesh/pkg/oauth"
)

func NewOAuthClientCredentialsClient(
	clientInfoProvider func(ctx context.Context) (*oauth.ClientInfo, error),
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
				currentToken, err := fetchToken(ctx, clientInfoProvider)
				if err != nil {
					return nil, fmt.Errorf("failed to refresh OAuth token: %w", err)
				}

				cachedToken = currentToken
				return currentToken, nil
			},
		},
	}

	return client
}

func fetchToken(ctx context.Context, clientInfoProvider func(ctx context.Context) (*oauth.ClientInfo, error)) (*oauth2.Token, error) {
	clientInfo, err := clientInfoProvider(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get OAuth client credentials: %w", err)
	}

	config := &clientcredentials.Config{
		ClientID:     clientInfo.ClientID,
		ClientSecret: clientInfo.ClientSecret,
		TokenURL:     clientInfo.TokenURL,
		Scopes:       clientInfo.Scopes,
	}

	return config.Token(ctx)
}
