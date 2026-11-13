package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/optional"
)

// fakeAuthServer serves authorization server metadata at the RFC 8414
// path-insertion location for an issuer that may sit under a path.
type fakeAuthServer struct {
	server     *httptest.Server
	issuerPath string
	issSupport bool
	// cimdSupport advertises client_id_metadata_document_supported.
	cimdSupport bool
	// noRegistration omits the registration endpoint from the metadata.
	noRegistration bool

	mu                sync.Mutex
	registrationCalls int
}

func newFakeAuthServer(t *testing.T, issuerPath string, issSupport bool) *fakeAuthServer {
	t.Helper()
	fake := &fakeAuthServer{issuerPath: issuerPath, issSupport: issSupport}
	mux := http.NewServeMux()

	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		fake.registrationCalls++
		fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"client_id":"dcr-client-id"}`)
	})

	metadataPath := "/.well-known/oauth-authorization-server"
	if trimmed := strings.Trim(issuerPath, "/"); trimmed != "" {
		metadataPath += "/" + trimmed
	}

	mux.HandleFunc(metadataPath, func(w http.ResponseWriter, r *http.Request) {
		registration := fake.issuer() + "/register"
		if fake.noRegistration {
			registration = ""
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{
			"issuer": %q,
			"authorization_endpoint": %q,
			"token_endpoint": %q,
			"registration_endpoint": %q,
			"response_types_supported": ["code"],
			"code_challenge_methods_supported": ["S256"],
			"authorization_response_iss_parameter_supported": %t,
			"client_id_metadata_document_supported": %t
		}`, fake.issuer(), fake.issuer()+"/authorize", fake.issuer()+"/token", registration, fake.issSupport, fake.cimdSupport)
	})

	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeAuthServer) registrations() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registrationCalls
}

func (f *fakeAuthServer) issuer() string {
	return f.server.URL + strings.TrimSuffix(f.issuerPath, "/")
}

// fakeResourceServer stands in for a protected MCP endpoint.
type fakeResourceServer struct {
	server *httptest.Server

	// endpointPath is the MCP endpoint's path.
	endpointPath string
	// advertiseChallenge controls whether the 401 names the metadata document.
	advertiseChallenge bool
	// challengeScope, when set, is advertised in the challenge.
	challengeScope string
	// prmPath is where the metadata document is served; empty serves none.
	prmPath string
	// prmResource is the resource identifier the document declares.
	prmResource string
	// authServers is the authorization_servers list in the document.
	authServers []string
	// prmScopes is scopes_supported in the document.
	prmScopes []string
}

func (f *fakeResourceServer) start(t *testing.T) {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc(f.endpointPath, func(w http.ResponseWriter, r *http.Request) {
		if f.advertiseChallenge {
			challenge := fmt.Sprintf(`Bearer realm="OAuth", resource_metadata=%q`, f.server.URL+f.prmPath)
			if f.challengeScope != "" {
				challenge += fmt.Sprintf(`, scope=%q`, f.challengeScope)
			}
			w.Header().Set("WWW-Authenticate", challenge)
		}
		w.WriteHeader(http.StatusUnauthorized)
	})

	if f.prmPath != "" {
		mux.HandleFunc(f.prmPath, func(w http.ResponseWriter, r *http.Request) {
			servers, _ := jsonStrings(f.authServers)
			scopes, _ := jsonStrings(f.prmScopes)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"resource": %q, "authorization_servers": %s, "scopes_supported": %s}`,
				f.prmResource, servers, scopes)
		})
	}

	f.server.Config.Handler = mux
}

func jsonStrings(values []string) (string, error) {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	return "[" + strings.Join(quoted, ",") + "]", nil
}

func newResourceServer(t *testing.T) *fakeResourceServer {
	t.Helper()
	fake := &fakeResourceServer{}
	fake.server = httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(fake.server.Close)
	return fake
}

func discover(t *testing.T, endpoint string) *AuthURLs {
	t.Helper()
	parsed, err := url.Parse(endpoint)
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	client := NewOAuthClient(&http.Client{}, nil, nil)
	urls, err := client.GetAuthURLs(context.Background(), parsed)
	if err != nil {
		t.Fatalf("GetAuthURLs: %v", err)
	}
	return urls
}

// The authorization server may live on another origin, under a path, with its
// metadata only at the RFC 8414 path-insertion location. Endpoints cannot be
// derived from the MCP URL in that case.
func TestDiscoveryFollowsChallengeToForeignAuthServer(t *testing.T) {
	authServer := newFakeAuthServer(t, "/login/oauth", true)

	resource := newResourceServer(t)
	resource.endpointPath = "/mcp"
	resource.advertiseChallenge = true
	resource.challengeScope = "repo read:org"
	resource.prmPath = "/.well-known/oauth-protected-resource/mcp"
	resource.prmResource = resource.server.URL + "/mcp"
	resource.authServers = []string{authServer.issuer()}
	resource.start(t)

	urls := discover(t, resource.server.URL+"/mcp")

	if urls.Issuer != authServer.issuer() {
		t.Errorf("issuer = %q, want %q", urls.Issuer, authServer.issuer())
	}
	if urls.AuthorizationEndpoint != authServer.issuer()+"/authorize" {
		t.Errorf("authorization endpoint = %q", urls.AuthorizationEndpoint)
	}
	if urls.TokenEndpoint != authServer.issuer()+"/token" {
		t.Errorf("token endpoint = %q", urls.TokenEndpoint)
	}
	if !urls.IssParameterSupported {
		t.Error("iss parameter support was not carried through")
	}
	// The challenge is authoritative for the current operation's scopes.
	if got := strings.Join(urls.Scopes, " "); got != "repo read:org" {
		t.Errorf("scopes = %q, want %q", got, "repo read:org")
	}
	if urls.Resource != resource.server.URL+"/mcp" {
		t.Errorf("resource = %q", urls.Resource)
	}
}

// With no challenge the client requests the well-known location directly, and the
// path of the endpoint is inserted so one origin can host several servers.
func TestDiscoveryUsesPathScopedWellKnownWithoutChallenge(t *testing.T) {
	authServer := newFakeAuthServer(t, "", false)

	resource := newResourceServer(t)
	resource.endpointPath = "/servers/one/mcp"
	resource.advertiseChallenge = false
	resource.prmPath = "/.well-known/oauth-protected-resource/servers/one/mcp"
	resource.prmResource = resource.server.URL + "/servers/one/mcp"
	resource.authServers = []string{authServer.issuer()}
	resource.prmScopes = []string{"read"}
	resource.start(t)

	urls := discover(t, resource.server.URL+"/servers/one/mcp")

	if urls.Issuer != authServer.issuer() {
		t.Errorf("issuer = %q, want %q", urls.Issuer, authServer.issuer())
	}
	// scopes_supported is the fallback when no challenge names any.
	if got := strings.Join(urls.Scopes, " "); got != "read" {
		t.Errorf("scopes = %q, want %q", got, "read")
	}
	if urls.IssParameterSupported {
		t.Error("iss support should be false when the server does not advertise it")
	}
}

// Some servers treat a trailing slash as part of their resource identity. The
// document has to match exactly, so both forms are attempted.
func TestDiscoveryToleratesTrailingSlashResource(t *testing.T) {
	authServer := newFakeAuthServer(t, "", false)

	resource := newResourceServer(t)
	resource.endpointPath = "/mcp/"
	resource.advertiseChallenge = true
	resource.prmPath = "/.well-known/oauth-protected-resource/mcp/"
	// Declared with the trailing slash, while discovery is asked for it too.
	resource.prmResource = resource.server.URL + "/mcp/"
	resource.authServers = []string{authServer.issuer()}
	resource.start(t)

	urls := discover(t, resource.server.URL+"/mcp/")

	if urls.Issuer != authServer.issuer() {
		t.Errorf("issuer = %q, want %q", urls.Issuer, authServer.issuer())
	}
	if urls.Resource != resource.server.URL+"/mcp/" {
		t.Errorf("resource = %q, want the trailing slash preserved", urls.Resource)
	}
}

// A server that publishes neither document still has to be usable, so discovery
// falls back to the endpoint layout mesh assumed before it read metadata.
func TestDiscoveryFallsBackWhenNothingIsPublished(t *testing.T) {
	resource := newResourceServer(t)
	resource.endpointPath = "/mcp"
	resource.advertiseChallenge = false
	resource.start(t)

	urls := discover(t, resource.server.URL+"/mcp")

	if urls.AuthorizationEndpoint != resource.server.URL+"/authorize" {
		t.Errorf("authorization endpoint = %q, want the assumed layout", urls.AuthorizationEndpoint)
	}
	if urls.TokenEndpoint != resource.server.URL+"/token" {
		t.Errorf("token endpoint = %q", urls.TokenEndpoint)
	}
	if urls.Issuer != "" {
		t.Errorf("issuer = %q, want empty so no iss check is attempted against a guess", urls.Issuer)
	}
}

func TestCanonicalResourceURI(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://Example.COM/mcp", "https://example.com/mcp"},
		{"https://example.com/mcp?x=1#frag", "https://example.com/mcp"},
		// A trailing slash may be part of the identifier, so it is preserved.
		{"https://example.com/mcp/", "https://example.com/mcp/"},
		{"https://example.com", "https://example.com"},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(tc.in)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.in, err)
		}
		if got := canonicalResourceURI(parsed); got != tc.want {
			t.Errorf("canonicalResourceURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProtectedResourceMetadataURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://example.com/mcp", "https://example.com/.well-known/oauth-protected-resource/mcp"},
		{"https://example.com/mcp/", "https://example.com/.well-known/oauth-protected-resource/mcp/"},
		{"https://example.com/", "https://example.com/.well-known/oauth-protected-resource"},
		{"https://example.com", "https://example.com/.well-known/oauth-protected-resource"},
		{"https://example.com/a/b/mcp", "https://example.com/.well-known/oauth-protected-resource/a/b/mcp"},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(tc.in)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.in, err)
		}
		if got := protectedResourceMetadataURL(parsed); got != tc.want {
			t.Errorf("protectedResourceMetadataURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// initiateFixture wires a resource server and authorization server together so
// the registration-selection paths can be exercised end to end.
func initiateFixture(t *testing.T, configure func(*fakeAuthServer)) (*fakeAuthServer, *url.URL) {
	t.Helper()

	authServer := newFakeAuthServer(t, "", false)
	if configure != nil {
		configure(authServer)
	}

	resource := newResourceServer(t)
	resource.endpointPath = "/mcp"
	resource.advertiseChallenge = true
	resource.prmPath = "/.well-known/oauth-protected-resource/mcp"
	resource.prmResource = resource.server.URL + "/mcp"
	resource.authServers = []string{authServer.issuer()}
	resource.prmScopes = []string{"read"}
	resource.start(t)

	endpoint, err := url.Parse(resource.server.URL + "/mcp")
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	return authServer, endpoint
}

func initiate(t *testing.T, endpoint *url.URL, metadataURL string, clientID optional.Optional[string]) (string, oauth.ExchangeStore, string) {
	t.Helper()

	store := oauth.NewMemExchangeStore()
	t.Cleanup(store.Close)

	var options *OAuthClientOptions
	if metadataURL != "" {
		options = &OAuthClientOptions{ClientIDMetadataURL: metadataURL}
	}
	client := NewOAuthClient(&http.Client{}, store, options)

	authURL, exchangeID, err := client.InitiateOAuth2Authorization(context.Background(), endpoint, &OAuthClientRegistrationInfo{
		ClientID:    clientID,
		ClientName:  "Partite AI",
		RedirectURL: "https://mesh.example.com/oauth/callback",
	})
	if err != nil {
		t.Fatalf("InitiateOAuth2Authorization: %v", err)
	}
	return authURL, store, exchangeID
}

// When the authorization server accepts a URL as the client_id, no client is
// registered.
func TestInitiateUsesClientIDMetadataDocumentWhenSupported(t *testing.T) {
	const metadataURL = "https://mesh.example.com/mcp/auth/client-metadata"

	authServer, endpoint := initiateFixture(t, func(as *fakeAuthServer) {
		as.cimdSupport = true
	})

	authURL, store, exchangeID := initiate(t, endpoint, metadataURL, optional.Optional[string]{})

	if got := authServer.registrations(); got != 0 {
		t.Errorf("registration endpoint called %d times, want 0", got)
	}

	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if got := parsed.Query().Get("client_id"); got != metadataURL {
		t.Errorf("client_id = %q, want the metadata document URL", got)
	}
	// RFC 8707: the token must be bound to this MCP server.
	if got := parsed.Query().Get("resource"); got == "" {
		t.Error("authorization request carries no resource parameter")
	}

	exchange, err := store.Get(context.Background(), exchangeID)
	if err != nil {
		t.Fatalf("Get exchange: %v", err)
	}
	if exchange.ClientID != metadataURL {
		t.Errorf("stored client id = %q, want the metadata document URL", exchange.ClientID)
	}
	if exchange.Resource == "" {
		t.Error("exchange recorded no resource for the token request")
	}
	if exchange.Issuer != authServer.issuer() {
		t.Errorf("exchange issuer = %q, want %q", exchange.Issuer, authServer.issuer())
	}
}

// The metadata document is one client shared by everyone, so its authorization
// requests ask the server to show its consent screen every time, including when
// a connection is authorized again with the client it stored. A client of one
// connection is not asked to.
func TestInitiateAsksForConsentOnlyForTheSharedClient(t *testing.T) {
	const metadataURL = "https://mesh.example.com/mcp/auth/client-metadata"
	for name, test := range map[string]struct {
		clientID optional.Optional[string]
		want     string
	}{
		"metadata document":                    {want: "consent"},
		"metadata document stored on a reauth": {clientID: optional.Of(metadataURL), want: "consent"},
		"configured client":                    {clientID: optional.Of("configured-client")},
	} {
		t.Run(name, func(t *testing.T) {
			_, endpoint := initiateFixture(t, func(as *fakeAuthServer) {
				as.cimdSupport = true
			})
			authURL, _, _ := initiate(t, endpoint, metadataURL, test.clientID)
			parsed, err := url.Parse(authURL)
			if err != nil {
				t.Fatalf("parse authorization URL: %v", err)
			}
			if got := parsed.Query().Get("prompt"); got != test.want {
				t.Errorf("prompt = %q, want %q", got, test.want)
			}
		})
	}

	t.Run("registered client", func(t *testing.T) {
		_, endpoint := initiateFixture(t, nil)
		authURL, _, _ := initiate(t, endpoint, metadataURL, optional.Optional[string]{})
		parsed, err := url.Parse(authURL)
		if err != nil {
			t.Fatalf("parse authorization URL: %v", err)
		}
		if got := parsed.Query().Get("prompt"); got != "" {
			t.Errorf("prompt = %q, want none", got)
		}
	})
}

// A server that does not advertise support must not be sent a URL as a client
// id; registration is used instead.
func TestInitiateFallsBackToRegistrationWithoutCIMDSupport(t *testing.T) {
	authServer, endpoint := initiateFixture(t, nil)

	authURL, _, _ := initiate(t, endpoint, "https://mesh.example.com/mcp/auth/client-metadata", optional.Optional[string]{})

	if got := authServer.registrations(); got != 1 {
		t.Errorf("registration endpoint called %d times, want 1", got)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if got := parsed.Query().Get("client_id"); got != "dcr-client-id" {
		t.Errorf("client_id = %q, want the registered client", got)
	}
}

// An explicitly configured client is the operator's intent and wins over both.
func TestInitiatePrefersConfiguredClientID(t *testing.T) {
	authServer, endpoint := initiateFixture(t, func(as *fakeAuthServer) {
		as.cimdSupport = true
	})

	authURL, _, _ := initiate(t, endpoint, "https://mesh.example.com/mcp/auth/client-metadata", optional.Of("configured-client"))

	if got := authServer.registrations(); got != 0 {
		t.Errorf("registration endpoint called %d times, want 0", got)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if got := parsed.Query().Get("client_id"); got != "configured-client" {
		t.Errorf("client_id = %q, want the configured client", got)
	}
}

// With no client id, no metadata document and no registration endpoint there is
// nothing to authorize as.
func TestInitiateFailsWithNoWayToIdentifyTheClient(t *testing.T) {
	_, endpoint := initiateFixture(t, func(as *fakeAuthServer) {
		as.noRegistration = true
	})

	store := oauth.NewMemExchangeStore()
	defer store.Close()
	client := NewOAuthClient(&http.Client{}, store, nil)

	_, _, err := client.InitiateOAuth2Authorization(context.Background(), endpoint, &OAuthClientRegistrationInfo{
		ClientName:  "Partite AI",
		RedirectURL: "https://mesh.example.com/oauth/callback",
	})
	if err == nil {
		t.Fatal("expected an error when the client cannot be identified")
	}
}

// The document's client_id must equal the URL it is served from, and its
// redirect URI must match what the authorization request sends.
func TestClientIDMetadataDocument(t *testing.T) {
	const metadataURL = "https://mesh.example.com/mcp/auth/client-metadata"
	const callbackPath = "/oauth/callback"

	handler := NewClientIDMetadataHandler(ClientIDMetadataConfig{
		MetadataURL:  metadataURL,
		ClientName:   "Partite AI",
		CallbackPath: callbackPath,
	})

	server := httptest.NewServer(baseurl.BaseURLMiddleware(nil, handler))
	defer server.Close()

	resp, err := http.Get(server.URL + "/mcp/auth/client-metadata")
	if err != nil {
		t.Fatalf("fetch document: %v", err)
	}
	defer resp.Body.Close()

	var document struct {
		ClientID                string   `json:"client_id"`
		ClientName              string   `json:"client_name"`
		ClientURI               string   `json:"client_uri"`
		RedirectURIs            []string `json:"redirect_uris"`
		GrantTypes              []string `json:"grant_types"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
		ApplicationType         string   `json:"application_type"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&document); err != nil {
		t.Fatalf("decode document: %v", err)
	}

	if document.ClientID != metadataURL {
		t.Errorf("client_id = %q, want the URL the document is served from", document.ClientID)
	}
	if len(document.RedirectURIs) != 1 || !strings.HasSuffix(document.RedirectURIs[0], callbackPath) {
		t.Errorf("redirect_uris = %v, want one ending in %q", document.RedirectURIs, callbackPath)
	}
	if document.TokenEndpointAuthMethod != "none" {
		t.Errorf("token_endpoint_auth_method = %q, want none for a public client", document.TokenEndpointAuthMethod)
	}
	// Declared so an OpenID Connect server does not apply native redirect rules.
	if document.ApplicationType != "web" {
		t.Errorf("application_type = %q, want web", document.ApplicationType)
	}
	if !slices.Contains(document.GrantTypes, "refresh_token") {
		t.Errorf("grant_types = %v, want refresh_token advertised", document.GrantTypes)
	}
}

// A pre-registered confidential client is used as supplied, with its secret kept
// for the token request rather than sent on the authorization request.
func TestInitiateUsesSuppliedClientIDAndSecret(t *testing.T) {
	authServer, endpoint := initiateFixture(t, func(as *fakeAuthServer) {
		// Both other mechanisms are available, to show the supplied client wins.
		as.cimdSupport = true
	})

	store := oauth.NewMemExchangeStore()
	defer store.Close()
	client := NewOAuthClient(&http.Client{}, store, &OAuthClientOptions{
		ClientIDMetadataURL: "https://mesh.example.com/mcp/auth/client-metadata",
	})

	authURL, exchangeID, err := client.InitiateOAuth2Authorization(context.Background(), endpoint, &OAuthClientRegistrationInfo{
		ClientID:     optional.Of("configured-client"),
		ClientSecret: optional.Of("configured-secret"),
		ClientName:   "Partite AI",
		RedirectURL:  "https://mesh.example.com/oauth/callback",
	})
	if err != nil {
		t.Fatalf("InitiateOAuth2Authorization: %v", err)
	}

	if got := authServer.registrations(); got != 0 {
		t.Errorf("registration endpoint called %d times, want 0", got)
	}

	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if got := parsed.Query().Get("client_id"); got != "configured-client" {
		t.Errorf("client_id = %q, want the supplied client", got)
	}
	// A secret must never be sent on the authorization request, which is sent through
	// the user's browser.
	if got := parsed.Query().Get("client_secret"); got != "" {
		t.Errorf("client_secret leaked onto the authorization URL: %q", got)
	}

	exchange, err := store.Get(context.Background(), exchangeID)
	if err != nil {
		t.Fatalf("Get exchange: %v", err)
	}
	if exchange.ClientID != "configured-client" {
		t.Errorf("stored client id = %q", exchange.ClientID)
	}
	if exchange.ClientSecret != "configured-secret" {
		t.Errorf("stored client secret = %q, want it kept for the token request", exchange.ClientSecret)
	}
}

// A supplied client with no secret is public and relies on PKCE.
func TestInitiateSuppliedClientWithoutSecretIsPublic(t *testing.T) {
	_, endpoint := initiateFixture(t, nil)

	store := oauth.NewMemExchangeStore()
	defer store.Close()
	client := NewOAuthClient(&http.Client{}, store, nil)

	authURL, exchangeID, err := client.InitiateOAuth2Authorization(context.Background(), endpoint, &OAuthClientRegistrationInfo{
		ClientID:    optional.Of("public-client"),
		ClientName:  "Partite AI",
		RedirectURL: "https://mesh.example.com/oauth/callback",
	})
	if err != nil {
		t.Fatalf("InitiateOAuth2Authorization: %v", err)
	}

	exchange, err := store.Get(context.Background(), exchangeID)
	if err != nil {
		t.Fatalf("Get exchange: %v", err)
	}
	if exchange.ClientSecret != "" {
		t.Errorf("client secret = %q, want none", exchange.ClientSecret)
	}
	if exchange.CodeVerifier == "" {
		t.Error("a public client must still use PKCE")
	}

	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if parsed.Query().Get("code_challenge") == "" {
		t.Error("the authorization request carries no PKCE challenge")
	}
}
