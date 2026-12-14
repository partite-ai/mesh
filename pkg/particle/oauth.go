package particle

import (
	"context"
	"fmt"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/partite-ai/mesh/pkg/oauth"
)

// OAuthExchangeStarter starts OAuth flows for particle credentials. The
// exchange-state is held in a shared oauth.ExchangeStore — the same store
// that backs mesh's MCP OAuth flows.
//
// Unlike MCP's OAuth flow, particle OAuth doesn't do discovery or Dynamic
// Client Registration — the manifest specifies the provider's authorization
// URL, token URL, and (for device flow) device authorization URL directly,
// and the user supplies the client_id and client_secret.
type OAuthExchangeStarter struct {
	store      oauth.ExchangeStore
	httpClient *http.Client
}

// NewOAuthExchangeStarter returns a starter whose device flows make their
// requests with httpClient.
func NewOAuthExchangeStarter(store oauth.ExchangeStore, httpClient *http.Client) *OAuthExchangeStarter {
	return &OAuthExchangeStarter{store: store, httpClient: httpClient}
}

// AuthCodeMethodConfig is the bridge between a manifest's OAuth2 method
// declaration and the shared oauth primitives.
type AuthCodeMethodConfig struct {
	AuthorizationURL string
	TokenURL         string
	ClientID         string
	ClientSecret     string // may be empty if PKCE-with-public-client (not currently exposed via API)
	Scopes           []string
	RedirectURL      string // mesh's /oauth/callback URL, externally addressable
}

// BeginAuthCodeExchange generates a PKCE verifier, stores a pending exchange,
// and returns the URL the user should be redirected to. The exchange
// resolves when the provider redirects back to RedirectURL and the shared
// CallbackHandler processes the request.
func (s *OAuthExchangeStarter) BeginAuthCodeExchange(ctx context.Context, cfg AuthCodeMethodConfig) (authorizeURL, exchangeID string, err error) {
	if cfg.AuthorizationURL == "" {
		return "", "", fmt.Errorf("particle oauth: AuthorizationURL is required")
	}
	if cfg.TokenURL == "" {
		return "", "", fmt.Errorf("particle oauth: TokenURL is required")
	}
	if cfg.RedirectURL == "" {
		return "", "", fmt.Errorf("particle oauth: RedirectURL is required")
	}

	pkceCode, err := oauth.GeneratePKCECode()
	if err != nil {
		return "", "", fmt.Errorf("generate PKCE code: %w", err)
	}

	exch := &oauth.Exchange{
		CodeVerifier: pkceCode,
		TokenURL:     cfg.TokenURL,
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Scopes:       cfg.Scopes,
		// The token request must repeat the redirect_uri from the
		// authorization request. Providers such as Google reject the
		// exchange when it is missing.
		RedirectURL: cfg.RedirectURL,
	}
	exchangeID, err = s.store.Store(ctx, exch)
	if err != nil {
		return "", "", fmt.Errorf("store exchange: %w", err)
	}

	oauthCfg := &oauth2.Config{
		ClientID:    cfg.ClientID,
		Endpoint:    oauth2.Endpoint{AuthURL: cfg.AuthorizationURL},
		RedirectURL: cfg.RedirectURL,
		Scopes:      cfg.Scopes,
	}
	options := append([]oauth2.AuthCodeOption{oauth2.S256ChallengeOption(pkceCode)}, oauth.RefreshTokenOptions(cfg.AuthorizationURL)...)
	authorizeURL = oauthCfg.AuthCodeURL(exchangeID, options...)
	return authorizeURL, exchangeID, nil
}

// BeginDeviceExchange starts an RFC 8628 device authorization flow.
type DeviceMethodConfig struct {
	DeviceAuthURL string
	TokenURL      string
	ClientID      string
	ClientSecret  string
	Scopes        []string
}

func (s *OAuthExchangeStarter) BeginDeviceExchange(ctx context.Context, cfg DeviceMethodConfig) (*oauth.DeviceAuthInfo, error) {
	return oauth.BeginDeviceAuthorization(ctx, s.httpClient, s.store, &oauth.DeviceAuthRequest{
		TokenURL:      cfg.TokenURL,
		DeviceAuthURL: cfg.DeviceAuthURL,
		ClientID:      cfg.ClientID,
		ClientSecret:  cfg.ClientSecret,
		Scopes:        cfg.Scopes,
	})
}

// ClientCredentialsRequest runs an RFC 6749 §4.4 client-credentials grant
// synchronously and returns the resulting token. No exchange is stored —
// this is a one-shot M2M call.
type ClientCredentialsRequest struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
}

// FetchClientCredentialsToken performs the grant immediately with httpClient
// and returns the resulting token, which shows the client's credentials work.
// The credential service mints a new token when this one expires.
func FetchClientCredentialsToken(ctx context.Context, httpClient *http.Client, req ClientCredentialsRequest) (*oauth2.Token, error) {
	if req.TokenURL == "" {
		return nil, fmt.Errorf("particle oauth: TokenURL is required")
	}
	if req.ClientID == "" {
		return nil, fmt.Errorf("particle oauth: ClientID is required")
	}
	cfg := &clientcredentials.Config{
		ClientID:     req.ClientID,
		ClientSecret: req.ClientSecret,
		TokenURL:     req.TokenURL,
		Scopes:       req.Scopes,
	}
	tok, err := cfg.Token(context.WithValue(ctx, oauth2.HTTPClient, httpClient))
	if err != nil {
		return nil, fmt.Errorf("client credentials grant: %w", oauth.WithoutResponseBody(err))
	}
	return tok, nil
}
