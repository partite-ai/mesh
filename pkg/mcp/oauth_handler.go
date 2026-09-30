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
//
// The transport enters here twice: before every outgoing request, to set the
// Authorization header, and after a request the server refused. Both take a
// context, and between them they cover every reason a token changes — expiry,
// noticed before the next request goes out, and rejection. So both go through
// ensureToken, which is the one place a token is refreshed and the one place a new
// one is written. The token source handed back does no I/O at all.
type storedTokenHandler struct {
	flow        AuthFlow
	clientStore OAuthClientInfoStore
	tokenStore  OAuthTokenStore

	mu sync.Mutex
	// held is the token last obtained, kept so an unexpired one is reused without
	// going back to storage or to the authorization server.
	held *oauth2.Token
	// stored is the access token storage is known to hold, so a refresh is written
	// once rather than on every request that follows it.
	stored string
}

var _ sdkauth.OAuthHandler = (*storedTokenHandler)(nil)

func newStoredTokenHandler(flow AuthFlow, clientStore OAuthClientInfoStore, tokenStore OAuthTokenStore) *storedTokenHandler {
	return &storedTokenHandler{flow: flow, clientStore: clientStore, tokenStore: tokenStore}
}

func (h *storedTokenHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	token, err := h.ensureToken(ctx, false)
	if err != nil {
		return nil, err
	}
	// Static: the token is already usable, and refreshing is this handler's job
	// rather than something the transport triggers from inside a getter.
	return oauth2.StaticTokenSource(token), nil
}

// Authorize runs when the server rejects a request. There is no interactive flow
// available here, so it makes one attempt at a fresh token; a second failure means
// the stored grant is no longer usable.
func (h *storedTokenHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}

	h.mu.Lock()
	tried := h.held != nil
	h.mu.Unlock()

	if !tried {
		return notAuthorizedError("The MCP server rejected the stored credentials. Reconnect this connection to authorize it again.")
	}

	if _, err := h.ensureToken(ctx, true); err != nil {
		log.Debug(ctx, "failed to refresh MCP OAuth token", "error", err)
		return notAuthorizedError("The MCP server rejected the stored credentials and they could not be refreshed. Reconnect this connection to authorize it again.")
	}
	return nil
}

// ensureToken returns a token the transport can use, refreshing it when the one
// held has expired or the server has just refused it.
//
// A refresh is one HTTP call to the authorization server followed by one write, both
// under the caller's context. That is the whole reason they belong together here: the
// refresh is already I/O with a context, so the write has one too, and nothing has to
// be carried to a later moment that has none.
func (h *storedTokenHandler) ensureToken(ctx context.Context, refused bool) (*oauth2.Token, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if !refused && h.held.Valid() {
		return h.held, nil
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
		// Nothing is stored for this flow: the client credentials are the grant, so
		// a token is cheap to mint again and worth nothing to keep.
		token, err := config.TokenSource(ctx).Token()
		if err != nil {
			return nil, err
		}
		h.held = token
		return token, nil

	case AuthFlowOAuthAuthorizationCode:
		grant := h.held
		if grant == nil || refused {
			// Storage may hold a newer token than this process refreshed, either
			// because another process refreshed it or because this one is being
			// told what it has is no longer accepted.
			grant, err = h.tokenStore.GetOAuthToken(ctx)
			if err != nil {
				return nil, fmt.Errorf("failed to get OAuth token: %w", err)
			}
			if grant == nil || (grant.AccessToken == "" && grant.RefreshToken == "") {
				return nil, notAuthorizedError("This MCP connection has not been authorized. Reconnect it to authorize.")
			}
			h.stored = grant.AccessToken
		}
		if refused {
			// The server refused what storage holds, so the access token is spent
			// whatever its expiry claims. Clearing it is what makes the refresh
			// token be used.
			spent := *grant
			spent.AccessToken = ""
			grant = &spent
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
		// Config.TokenSource returns the token unchanged while it is still valid and
		// exchanges the refresh token when it is not, so this both checks and
		// refreshes.
		token, err := config.TokenSource(ctx, grant).Token()
		if err != nil {
			return nil, err
		}
		h.held = token

		if token.AccessToken != h.stored {
			// Written here so other processes reuse it rather than each refreshing
			// separately, and so a rotated refresh token is not lost.
			if err := h.tokenStore.StoreOAuthToken(ctx, token); err != nil {
				// The token is usable even if it could not be written; the next
				// refresh will simply happen again.
				log.Error(ctx, "failed to store refreshed OAuth token", "error", err)
			} else {
				h.stored = token.AccessToken
			}
		}
		return token, nil

	default:
		return nil, fmt.Errorf("auth flow %d does not use OAuth tokens", h.flow)
	}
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
