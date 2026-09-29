package mcp

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/oauth"
)

// storedTokenHandler supplies access tokens to the MCP transport from mesh's
// own credential storage. Authorization happens out of band, through the
// connection configuration API, so this handler never drives an interactive
// flow: it refreshes what it has and reports when a reconnect is needed.
type storedTokenHandler struct {
	flow        AuthFlow
	clientStore OAuthClientInfoStore
	tokenStore  OAuthTokenStore

	mu     sync.Mutex
	source oauth2.TokenSource
}

var _ sdkauth.OAuthHandler = (*storedTokenHandler)(nil)

func newStoredTokenHandler(flow AuthFlow, clientStore OAuthClientInfoStore, tokenStore OAuthTokenStore) *storedTokenHandler {
	return &storedTokenHandler{flow: flow, clientStore: clientStore, tokenStore: tokenStore}
}

func (h *storedTokenHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.source != nil {
		return h.source, nil
	}

	clientInfo, err := h.clientStore.GetOAuthClientInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get OAuth client info: %w", err)
	}
	if clientInfo == nil {
		return nil, notAuthorizedError("This MCP connection has no stored OAuth client. Reconnect it to authorize.")
	}

	switch h.flow {
	case AuthFlowOAuthClientCredentials:
		config := &clientcredentials.Config{
			ClientID:     clientInfo.ClientID,
			ClientSecret: clientInfo.ClientSecret,
			TokenURL:     clientInfo.TokenURL,
			Scopes:       clientInfo.Scopes,
			AuthStyle:    oauth.TokenEndpointAuthStyle(clientInfo.TokenEndpointAuthMethod),
		}
		h.source = config.TokenSource(ctx)

	case AuthFlowOAuthAuthorizationCode:
		stored, err := h.tokenStore.GetOAuthToken(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get OAuth token: %w", err)
		}
		if stored == nil || (stored.AccessToken == "" && stored.RefreshToken == "") {
			return nil, notAuthorizedError("This MCP connection has not been authorized. Reconnect it to authorize.")
		}

		config := &oauth2.Config{
			ClientID:     clientInfo.ClientID,
			ClientSecret: clientInfo.ClientSecret,
			Endpoint: oauth2.Endpoint{
				TokenURL:  clientInfo.TokenURL,
				AuthStyle: oauth.TokenEndpointAuthStyle(clientInfo.TokenEndpointAuthMethod),
			},
			Scopes: clientInfo.Scopes,
		}
		// Config.TokenSource refreshes with the stored refresh token once the
		// access token expires; the wrapper persists whatever it produces.
		h.source = &persistingTokenSource{
			inner:    config.TokenSource(ctx, stored),
			store:    h.tokenStore,
			lastSeen: stored.AccessToken,
		}

	default:
		return nil, fmt.Errorf("auth flow %d does not use OAuth tokens", h.flow)
	}

	return h.source, nil
}

// Authorize runs when the server rejects a request. There is no interactive
// flow available here, so the cached source is dropped to force one refresh
// attempt; a second failure means the stored grant is no longer usable.
func (h *storedTokenHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}

	h.mu.Lock()
	hadSource := h.source != nil
	h.source = nil
	h.mu.Unlock()

	if !hadSource {
		return notAuthorizedError("The MCP server rejected the stored credentials. Reconnect this connection to authorize it again.")
	}

	source, err := h.TokenSource(ctx)
	if err != nil {
		return err
	}
	if _, err := source.Token(); err != nil {
		log.Debug(ctx, "failed to refresh MCP OAuth token", "error", err)
		h.mu.Lock()
		h.source = nil
		h.mu.Unlock()
		return notAuthorizedError("The MCP server rejected the stored credentials and they could not be refreshed. Reconnect this connection to authorize it again.")
	}
	return nil
}

// persistingTokenSource writes refreshed tokens back to storage so other
// processes reuse them instead of each refreshing separately.
type persistingTokenSource struct {
	inner oauth2.TokenSource
	store OAuthTokenStore

	mu       sync.Mutex
	lastSeen string
}

func (s *persistingTokenSource) Token() (*oauth2.Token, error) {
	token, err := s.inner.Token()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	changed := token.AccessToken != s.lastSeen
	if changed {
		s.lastSeen = token.AccessToken
	}
	s.mu.Unlock()

	if changed {
		if err := s.store.StoreOAuthToken(context.Background(), token); err != nil {
			// The token is usable even if it could not be persisted; the next
			// process will just refresh again.
			log.Error(context.Background(), "failed to store refreshed OAuth token", "error", err)
		}
	}
	return token, nil
}

func notAuthorizedError(message string) error {
	return errors.Enhanced(errors.New(message)).WithUserMessage(message)
}

// NewOAuthClientCredentialsClient returns an HTTP client that authenticates with
// the client-credentials grant. Used for testing credentials that a caller
// supplied inline and which are not stored yet, so it resolves its
// configuration lazily on the first request.
func NewOAuthClientCredentialsClient(
	clientInfoProvider func(ctx context.Context) (*oauth.ClientInfo, error),
	roundTripper http.RoundTripper,
) *http.Client {
	var mu sync.Mutex
	var cached *oauth2.Token

	return &http.Client{
		Transport: &oauthTransport{
			roundTripper: roundTripper,
			tokenProvider: func(ctx context.Context) (*oauth2.Token, error) {
				mu.Lock()
				defer mu.Unlock()

				if cached != nil && cached.Valid() {
					return cached, nil
				}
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
				token, err := config.Token(ctx)
				if err != nil {
					return nil, err
				}
				cached = token
				return token, nil
			},
		},
	}
}

// oauthTransport attaches a bearer token to each request, taking the request's
// context so token fetches inherit its deadline and cancellation.
type oauthTransport struct {
	roundTripper  http.RoundTripper
	tokenProvider func(ctx context.Context) (*oauth2.Token, error)
}

func (t *oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.tokenProvider(req.Context())
	if err != nil {
		return nil, fmt.Errorf("failed to get token: %w", err)
	}
	token.SetAuthHeader(req)

	roundTripper := t.roundTripper
	if roundTripper == nil {
		roundTripper = http.DefaultTransport
	}
	return roundTripper.RoundTrip(req)
}
