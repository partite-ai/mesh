package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/optional"
)

// OAuthClientInfo is an alias for oauth.ClientInfo so existing call sites in
// adapter packages keep compiling unchanged.
type OAuthClientInfo = oauth.ClientInfo

// OAuthTokens supplies the access tokens of an OAuth connection.
type OAuthTokens interface {
	// AccessToken returns a token to send, renewing it first if it is about to
	// expire.
	AccessToken(ctx context.Context) (*oauth2.Token, error)
	// Rejected reports that the server refused accessToken.
	Rejected(ctx context.Context, accessToken string) error
}

// CredentialTokens supplies a connection's tokens from a credential service.
type CredentialTokens struct {
	service credential.Service
	key     credential.Key
}

var _ OAuthTokens = (*CredentialTokens)(nil)

func NewCredentialTokens(service credential.Service, key credential.Key) *CredentialTokens {
	return &CredentialTokens{service: service, key: key}
}

func (t *CredentialTokens) AccessToken(ctx context.Context) (*oauth2.Token, error) {
	token, err := t.service.AccessToken(ctx, t.key)
	switch {
	case errors.Is(err, credential.ErrNotFound):
		return nil, notAuthorizedError("This MCP connection has not been authorized. Reconnect it to authorize.")
	case errors.Is(err, credential.ErrReauthorize):
		log.Debug(ctx, "the MCP connection's OAuth grant was refused", "error", err)
		return nil, notAuthorizedError("The MCP server's authorization has lapsed. Reconnect this connection to authorize it again.")
	}
	return token, err
}

func (t *CredentialTokens) Rejected(ctx context.Context, accessToken string) error {
	return t.service.Rejected(ctx, t.key, accessToken)
}

// OAuthClientRegistrationInfo is the user-facing input to MCP's OAuth
// initiate path. Combines DCR config (ClientName/ClientURI/LogoURI) with the
// caller's redirect URL and required scopes.
type OAuthClientRegistrationInfo struct {
	// ClientID names an already-registered client. Empty falls through to a
	// client ID metadata document, then to Dynamic Client Registration.
	ClientID optional.Optional[string]
	// ClientSecret accompanies ClientID for a confidential client. It is sent on
	// the token request, never on the authorization request. Empty means the
	// client is public and relies on PKCE alone.
	ClientSecret optional.Optional[string]

	ClientName  string
	RedirectURL string
	ClientURI   string
	LogoURI     string
	Scopes      []string
}

// OAuthClientOptions configures optional behaviour of the OAuth client.
type OAuthClientOptions struct {
	// ClientIDMetadataURL is the absolute HTTPS URL at which this deployment
	// serves its OAuth Client ID Metadata Document. When set, and when an
	// authorization server advertises support for it, the URL is used directly
	// as the client_id and no client is registered. Empty falls back to Dynamic
	// Client Registration.
	ClientIDMetadataURL string
}

// OAuthClient drives MCP's OAuth flows: authorization server discovery, client
// registration, and the PKCE-protected authorization-code exchange. Pending
// exchange state is held in a shared oauth.ExchangeStore.
type OAuthClient struct {
	httpClient    *http.Client
	exchangeStore oauth.ExchangeStore
	options       OAuthClientOptions
}

func NewOAuthClient(httpClient *http.Client, exchangeStore oauth.ExchangeStore, options *OAuthClientOptions) *OAuthClient {
	client := &OAuthClient{
		httpClient:    httpClient,
		exchangeStore: exchangeStore,
	}
	if options != nil {
		client.options = *options
	}
	return client
}

func (c *OAuthClient) InitiateOAuth2Authorization(ctx context.Context, targetURL *url.URL, clientInfo *OAuthClientRegistrationInfo) (string, string, error) {
	// Discovery uses the full endpoint URL: the resource metadata document is
	// located by inserting the endpoint's path, and the path is part of the
	// canonical resource identifier.
	urls, err := c.GetAuthURLs(ctx, targetURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to get auth URLs: %w", err)
	}

	// The caller's scopes win; otherwise take what the resource advertised.
	scopes := clientInfo.Scopes
	if len(scopes) == 0 {
		scopes = urls.Scopes
	}

	exchange := oauth.Exchange{
		TokenURL:              urls.TokenEndpoint,
		Scopes:                scopes,
		Issuer:                urls.Issuer,
		IssParameterSupported: urls.IssParameterSupported,
		Resource:              urls.Resource,
		RedirectURL:           clientInfo.RedirectURL,

		TokenEndpointAuthMethod: urls.TokenEndpointAuthMethod,
	}

	switch {
	case clientInfo.ClientID.Value() != "":
		// An operator-configured or previously registered client is explicit
		// intent and is used as given, with its secret when it has one.
		exchange.ClientID = clientInfo.ClientID.Value()
		exchange.ClientSecret = clientInfo.ClientSecret.Value()

	case c.options.ClientIDMetadataURL != "" && urls.ClientIDMetadataSupported:
		// The metadata document's own URL is the client_id; the authorization
		// server fetches it instead of the client registering.
		log.Debug(ctx, "using a client ID metadata document", "clientID", c.options.ClientIDMetadataURL)
		exchange.ClientID = c.options.ClientIDMetadataURL

	case urls.RegistrationEndpoint != "":
		registration := *clientInfo
		registration.Scopes = scopes
		clientID, clientSecret, clientExpiry, err := registerClient(ctx, c.httpClient, urls.RegistrationEndpoint, &registration)
		if err != nil {
			return "", "", fmt.Errorf("failed to register client: %w", err)
		}
		exchange.ClientID = clientID
		exchange.ClientSecret = clientSecret
		exchange.ClientExpiry = clientExpiry

	default:
		return "", "", fmt.Errorf("no client ID provided, no client ID metadata document configured, and no registration endpoint available")
	}

	oauthConfig := &oauth2.Config{
		ClientID:    exchange.ClientID,
		Endpoint:    oauth2.Endpoint{AuthURL: urls.AuthorizationEndpoint},
		RedirectURL: clientInfo.RedirectURL,
		Scopes:      scopes,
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

	options := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(pkceCode)}
	if exchange.Resource != "" {
		// RFC 8707: bind the issued token to this MCP server as its audience.
		options = append(options, oauth2.SetAuthURLParam("resource", exchange.Resource))
	}
	if c.options.ClientIDMetadataURL != "" && exchange.ClientID == c.options.ClientIDMetadataURL {
		options = append(options, oauth2.SetAuthURLParam("prompt", "consent"))
	}
	options = append(options, oauth.RefreshTokenOptions(urls.AuthorizationEndpoint)...)

	authURL := oauthConfig.AuthCodeURL(exchangeID, options...)
	return authURL, exchangeID, nil
}

func (c *OAuthClient) ConsumeExchange(ctx context.Context, exchangeID string) (*oauth.ClientInfo, *oauth2.Token, error) {
	return c.exchangeStore.Consume(ctx, exchangeID)
}

// PeekExchange reads a completed exchange without consuming it, so its result
// can be tested before the caller commits to storing it.
func (c *OAuthClient) PeekExchange(ctx context.Context, exchangeID string) (*oauth.ClientInfo, *oauth2.Token, error) {
	return c.exchangeStore.Peek(ctx, exchangeID)
}

func (c *OAuthClient) GetExchangeStatus(ctx context.Context, exchangeID string) (oauth.ExchangeState, string, error) {
	return c.exchangeStore.Status(ctx, exchangeID)
}

// registerClient performs Dynamic Client Registration. DCR is deprecated in
// favour of Client ID Metadata Documents, but remains the only option for
// authorization servers that do not support them.
func registerClient(ctx context.Context, httpClient *http.Client, registrationURL string, clientInfo *OAuthClientRegistrationInfo) (string, string, optional.Optional[time.Time], error) {
	var none optional.Optional[time.Time]

	metadata := &oauthex.ClientRegistrationMetadata{
		ClientName:              clientInfo.ClientName,
		RedirectURIs:            []string{clientInfo.RedirectURL},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
		// Declared so an OpenID Connect authorization server does not apply
		// native-client redirect rules to a web redirect URI.
		ApplicationType: "web",
		ClientURI:       clientInfo.ClientURI,
		LogoURI:         clientInfo.LogoURI,
		Scope:           strings.Join(clientInfo.Scopes, " "),
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	registered, err := oauthex.RegisterClient(ctx, registrationURL, metadata, httpClient)
	if err != nil {
		log.Debug(ctx, "failed to register client", "endpoint", registrationURL, "error", err)
		return "", "", none, errors.WithMessage(
			fmt.Errorf("failed to register client: %w", err),
			"Could not register an OAuth client with the authorization server",
		)
	}
	if registered.ClientID == "" {
		return "", "", none, fmt.Errorf("client ID is empty")
	}

	var expiry optional.Optional[time.Time]
	if !registered.ClientSecretExpiresAt.IsZero() {
		expiry = optional.Of(registered.ClientSecretExpiresAt)
	}
	return registered.ClientID, registered.ClientSecret, expiry, nil
}

func authBaseURL(endpointURL *url.URL) *url.URL {
	authURL := *endpointURL
	authURL.Path = "/"
	return &authURL
}
