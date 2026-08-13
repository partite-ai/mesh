package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/optional"
	"golang.org/x/oauth2"
)

// OAuthClientInfo is an alias for oauth.ClientInfo so existing call sites in
// adapter packages keep compiling unchanged.
type OAuthClientInfo = oauth.ClientInfo

// OAuthClientInfoStore reads the stored OAuth client info for a connection
// (clientID/secret/scopes). MCP connection types implement this.
type OAuthClientInfoStore interface {
	GetOAuthClientInfo(ctx context.Context) (*oauth.ClientInfo, error)
}

// OAuthTokenStore reads and writes the OAuth access/refresh token bundle for
// a connection.
type OAuthTokenStore interface {
	StoreOAuthToken(ctx context.Context, token *oauth2.Token) error
	GetOAuthToken(ctx context.Context) (*oauth2.Token, error)
}

// OAuthConnection couples an authenticating MCP connection to its OAuth
// metadata stores.
type OAuthConnection interface {
	AuthenticatingConnection
	OAuthConnectionInfo() *OAuthConnectionInfo
}

type OAuthConnectionInfo struct {
	BaseURL         *url.URL
	ClientInfoStore OAuthClientInfoStore
	TokenStore      OAuthTokenStore
}

// OAuthClientRegistrationInfo is the user-facing input to MCP's OAuth
// initiate path. Combines DCR config (ClientName/ClientURI/LogoURI) with the
// caller's redirect URL and required scopes.
type OAuthClientRegistrationInfo struct {
	ClientID    optional.Optional[string] // empty → mesh will register a new client via DCR
	ClientName  string
	RedirectURL string
	ClientURI   string
	LogoURI     string
	Scopes      []string
}

// OAuthClient orchestrates MCP-specific OAuth flows: discovery via
// `.well-known/oauth-authorization-server`, optional Dynamic Client
// Registration (RFC 7591), and PKCE-protected authorization-code exchange.
// Refresh/exchange state is held in a shared oauth.ExchangeStore.
type OAuthClient struct {
	httpClient    *http.Client
	exchangeStore oauth.ExchangeStore
}

func NewOAuthClient(httpClient *http.Client, exchangeStore oauth.ExchangeStore) *OAuthClient {
	return &OAuthClient{
		httpClient:    httpClient,
		exchangeStore: exchangeStore,
	}
}

func (c *OAuthClient) InitiateOAuth2Authorization(ctx context.Context, targetURL *url.URL, clientInfo *OAuthClientRegistrationInfo) (string, string, error) {
	baseURL := authBaseURL(targetURL)
	urls, err := c.GetAuthURLs(ctx, baseURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to get auth URLs: %w", err)
	}

	var exchange oauth.Exchange
	exchange.TokenURL = urls.TokenEndpoint

	if clientInfo.ClientID.Value() == "" {
		if urls.RegistrationEndpoint == "" {
			return "", "", fmt.Errorf("no client ID provided and no registration endpoint available")
		}
		clientID, clientSecret, clientExpiry, err := registerClient(ctx, c.httpClient, urls.RegistrationEndpoint, clientInfo)
		if err != nil {
			return "", "", fmt.Errorf("failed to register client: %w", err)
		}
		exchange.ClientID = clientID
		exchange.ClientSecret = clientSecret
		exchange.ClientExpiry = clientExpiry
		exchange.Scopes = clientInfo.Scopes
	} else {
		exchange.ClientID = clientInfo.ClientID.Value()
		exchange.Scopes = clientInfo.Scopes
	}

	oauthConfig := &oauth2.Config{
		ClientID:    exchange.ClientID,
		Endpoint:    oauth2.Endpoint{AuthURL: urls.AuthorizationEndpoint},
		RedirectURL: clientInfo.RedirectURL,
		Scopes:      clientInfo.Scopes,
	}

	pkceCode, err := oauth.GeneratePKCECode()
	if err != nil {
		return "", "", fmt.Errorf("failed to generate PKCE code: %w", err)
	}
	exchange.CodeVerifier = pkceCode

	exchangeID, err := c.exchangeStore.Store(ctx, &exchange)
	if err != nil {
		return "", "", fmt.Errorf("failed to store exchange state: %w", err)
	}

	authURL := oauthConfig.AuthCodeURL(exchangeID, oauth2.S256ChallengeOption(pkceCode))
	return authURL, exchangeID, nil
}

func (c *OAuthClient) ConsumeExchange(ctx context.Context, exchangeID string) (*oauth.ClientInfo, *oauth2.Token, error) {
	return c.exchangeStore.Consume(ctx, exchangeID)
}

func (c *OAuthClient) GetExchangeStatus(ctx context.Context, exchangeID string) (bool, string, error) {
	return c.exchangeStore.Status(ctx, exchangeID)
}

type AuthURLs struct {
	AuthorizationEndpoint string
	TokenEndpoint         string
	RegistrationEndpoint  string
}

func (c *OAuthClient) GetAuthURLs(ctx context.Context, targetURL *url.URL) (*AuthURLs, error) {
	baseURL := authBaseURL(targetURL)
	metadataURL := baseURL.JoinPath("/.well-known/oauth-authorization-server")

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, metadataURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("MCP-Protocol-Version", latestSupportedMcpVersion)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to perform request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Debug(ctx, "failed to get auth URLs", "status", resp.StatusCode)
		return &AuthURLs{
			AuthorizationEndpoint: baseURL.JoinPath("/authorize").String(),
			TokenEndpoint:         baseURL.JoinPath("/token").String(),
			RegistrationEndpoint:  baseURL.JoinPath("/register").String(),
		}, nil
	}

	var metadata struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		RegistrationEndpoint  string `json:"registration_endpoint"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&metadata); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &AuthURLs{
		AuthorizationEndpoint: metadata.AuthorizationEndpoint,
		TokenEndpoint:         metadata.TokenEndpoint,
		RegistrationEndpoint:  metadata.RegistrationEndpoint,
	}, nil
}

func registerClient(ctx context.Context, httpClient *http.Client, registrationURL string, clientInfo *OAuthClientRegistrationInfo) (string, string, optional.Optional[time.Time], error) {
	clientData := map[string]interface{}{
		"client_name":                clientInfo.ClientName,
		"redirect_uris":              []string{clientInfo.RedirectURL},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	if clientInfo.ClientURI != "" {
		clientData["client_uri"] = clientInfo.ClientURI
	}
	if clientInfo.LogoURI != "" {
		clientData["logo_uri"] = clientInfo.LogoURI
	}

	body, err := json.Marshal(clientData)
	if err != nil {
		return "", "", optional.Optional[time.Time]{}, fmt.Errorf("failed to marshal client data: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, registrationURL, bytes.NewReader(body))
	if err != nil {
		return "", "", optional.Optional[time.Time]{}, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", optional.Optional[time.Time]{}, fmt.Errorf("failed to perform request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		log.Debug(ctx, "failed to register client", "status", resp.StatusCode)
		if resp.Header.Get("Content-Type") == "application/json" {
			var errorResponse struct {
				Error            string `json:"error"`
				ErrorDescription string `json:"error_description"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&errorResponse); err == nil {
				return "", "", optional.Optional[time.Time]{}, fmt.Errorf("failed to register client: %s: %s", errorResponse.Error, errorResponse.ErrorDescription)
			}
		}
		err := fmt.Errorf("failed to register client: %s", resp.Status)
		if resp.StatusCode == http.StatusNotFound {
			err = errors.WithMessage(err, "Client registration endpoint not found")
		}
		return "", "", optional.Optional[time.Time]{}, err
	}

	var clientDataResponse struct {
		ClientID              string `json:"client_id"`
		ClientSecret          string `json:"client_secret"`
		ClientSecretExpiresAt int    `json:"client_secret_expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&clientDataResponse); err != nil {
		return "", "", optional.Optional[time.Time]{}, fmt.Errorf("failed to decode response: %w", err)
	}

	clientID := clientDataResponse.ClientID
	clientSecret := clientDataResponse.ClientSecret
	if clientID == "" {
		return "", "", optional.Optional[time.Time]{}, fmt.Errorf("client ID is empty")
	}
	var expiration optional.Optional[time.Time]
	if clientDataResponse.ClientSecretExpiresAt != 0 {
		expiration = optional.Of(time.Unix(int64(clientDataResponse.ClientSecretExpiresAt), 0))
	}
	return clientID, clientSecret, expiration, nil
}

type oauthTransport struct {
	roundTripper  http.RoundTripper
	tokenProvider func(ctx context.Context) (*oauth2.Token, error)
}

// RoundTrip authorizes and authenticates the request with an access token
// from Transport's Source.
func (t *oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.tokenProvider(req.Context())
	if err != nil {
		return nil, fmt.Errorf("failed to get token: %w", err)
	}
	token.SetAuthHeader(req)
	return t.roundTripper.RoundTrip(req)
}

func authBaseURL(endpointURL *url.URL) *url.URL {
	authURL := *endpointURL
	authURL.Path = "/"
	return &authURL
}
