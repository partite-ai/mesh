package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/oauth"
)

// fakeMcpConfigStore stands in for the connection store, handing back the
// configuration of a stored HTTP connection.
type fakeMcpConfigStore struct {
	config *mcp.StreamableHTTPConfig
	err    error
}

func (s *fakeMcpConfigStore) GetConnection(context.Context, string) (mcp.Connection, error) {
	return nil, fmt.Errorf("GetConnection is not used by connection testing")
}

func (s *fakeMcpConfigStore) GetStreamableHTTPConfig(context.Context, string) (*mcp.StreamableHTTPConfig, error) {
	if s.err != nil {
		return nil, s.err
	}
	// A copy, so one test's overlay cannot leak into the stored configuration.
	config := *s.config
	return &config, nil
}

// credentialTarget is an MCP server that records how it was called. It speaks
// enough of the protocol to complete a handshake, because a connection test
// establishes a real session rather than probing with a bare request.
type credentialTarget struct {
	server *httptest.Server

	mu            sync.Mutex
	paths         map[string]int
	authorization string
	customHeader  string

	// unauthorized makes the endpoint reject the request.
	unauthorized bool
	// forbidden makes the endpoint refuse with a scope challenge.
	forbidden bool
}

func newCredentialTarget(t *testing.T) *credentialTarget {
	t.Helper()
	target := &credentialTarget{paths: map[string]int{}}

	mux := http.NewServeMux()
	for _, path := range []string{"/mcp", "/other"} {
		mux.HandleFunc(path, target.serveMCP)
	}

	// Enough OAuth metadata for the client-credentials flow to resolve a token.
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"response_types_supported":["code"]}`,
			target.server.URL, target.server.URL+"/authorize", target.server.URL+"/token")
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"issued-token","token_type":"Bearer","expires_in":3600}`)
	})

	target.server = httptest.NewServer(mux)
	t.Cleanup(target.server.Close)
	return target
}

func (t *credentialTarget) serveMCP(w http.ResponseWriter, r *http.Request) {
	t.mu.Lock()
	t.paths[r.URL.Path]++
	t.authorization = r.Header.Get("Authorization")
	t.customHeader = r.Header.Get("X-Api-Key")
	unauthorized := t.unauthorized
	forbidden := t.forbidden
	t.mu.Unlock()

	if unauthorized {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if forbidden {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="tools:read"`)
		w.WriteHeader(http.StatusForbidden)
		return
	}

	var request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(request.ID) == 0 {
		w.WriteHeader(http.StatusAccepted) // A notification.
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if request.Method != "initialize" {
		// Including server/discover: this server speaks only the legacy era, so
		// the client falls back to the initialize handshake.
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"Method not found"}}`, request.ID)
		return
	}
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}}`, request.ID)
}

func (t *credentialTarget) endpoint(path string) *url.URL {
	parsed, err := url.Parse(t.server.URL + path)
	if err != nil {
		panic(err)
	}
	return parsed
}

func (t *credentialTarget) observed() (paths map[string]int, authorization string, custom string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	paths = map[string]int{}
	for path, count := range t.paths {
		paths[path] = count
	}
	return paths, t.authorization, t.customHeader
}

func newCredentialResolver(t *testing.T, store mcp.ConnectionStore) *queryResolver {
	return newCredentialResolverWithExchanges(t, store, nil)
}

func newCredentialResolverWithExchanges(t *testing.T, store mcp.ConnectionStore, exchanges oauth.ExchangeStore) *queryResolver {
	return &queryResolver{&Resolver{
		db:                 emptyTestDB(t),
		mcpConnectionStore: store,
		mcpRoundTripper:    http.DefaultTransport,
		oauthClient:        mcp.NewOAuthClient(&http.Client{}, exchanges, nil),
		scopeChecker:       &authz.AllowAllScopeChecker{},
	}}
}

func storedConnectionID(t *testing.T) *common.EntityID[configuration.McpConnection] {
	t.Helper()
	id := common.EntityID[configuration.McpConnection](42)
	return &id
}

// Arguments that cannot describe a single test have to be refused rather than
// silently resolved one way or the other.
func TestMcpConnectionResolverValidation(t *testing.T) {
	target := newCredentialTarget(t)
	endpoint := target.server.URL + "/mcp"
	resolver := newCredentialResolver(t, &fakeMcpConfigStore{})

	basic := &model.McpConnectionBasicCredentials{Username: "u", Password: "p"}
	header := &model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "k"}
	yes := true

	cases := []struct {
		name string
		call func() (*model.AuthenticationResult, error)
		want string
	}{
		{
			name: "two kinds of credentials",
			call: func() (*model.AuthenticationResult, error) {
				return resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, basic, header, nil)
			},
			want: "at most one kind of credentials",
		},
		{
			name: "credentials with noCredentials",
			call: func() (*model.AuthenticationResult, error) {
				return resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, basic, nil, &yes)
			},
			want: "cannot be combined",
		},
		{
			name: "neither connection nor url",
			call: func() (*model.AuthenticationResult, error) {
				return resolver.TestMcpConnection(context.Background(), nil, nil, nil, nil, basic, nil, nil)
			},
			want: "either mcpConnectionID or targetUrl",
		},
		{
			name: "url with nothing to authenticate with",
			call: func() (*model.AuthenticationResult, error) {
				return resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, nil, nil, nil)
			},
			want: "supply credentials or set noCredentials",
		},
		{
			name: "relative url",
			call: func() (*model.AuthenticationResult, error) {
				relative := "/mcp"
				return resolver.TestMcpConnection(context.Background(), nil, &relative, nil, nil, basic, nil, nil)
			},
			want: "must be absolute",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.call()
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}
}

// A URL and credentials with no stored connection tests exactly what was given.
func TestMcpConnectionResolverWithoutStoredConnection(t *testing.T) {
	target := newCredentialTarget(t)
	resolver := newCredentialResolver(t, &fakeMcpConfigStore{})
	endpoint := target.server.URL + "/mcp"

	result, err := resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, nil,
		&model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "supplied-key"}, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	paths, _, custom := target.observed()
	if paths["/mcp"] == 0 {
		t.Errorf("paths = %v, want the supplied endpoint to be called", paths)
	}
	if custom != "supplied-key" {
		t.Errorf("custom header = %q, want the supplied credentials", custom)
	}
}

// targetUrl replaces the stored connection's endpoint while its credentials are
// kept, which is what testing a URL change looks like.
func TestMcpConnectionResolverOverridesEndpoint(t *testing.T) {
	target := newCredentialTarget(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		ID:           "stored",
		Endpoint:     target.endpoint("/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-key",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newCredentialResolver(t, store)

	replacement := target.server.URL + "/other"
	result, err := resolver.TestMcpConnection(context.Background(), storedConnectionID(t), &replacement, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	paths, _, _ := target.observed()
	if paths["/other"] == 0 || paths["/mcp"] != 0 {
		t.Errorf("paths = %v, want only the replacement endpoint to be called", paths)
	}
}

// Supplied credentials replace the stored ones rather than being added to them.
func TestMcpConnectionResolverOverridesCredentials(t *testing.T) {
	target := newCredentialTarget(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		ID:           "stored",
		Endpoint:     target.endpoint("/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-key",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newCredentialResolver(t, store)

	result, err := resolver.TestMcpConnection(context.Background(), storedConnectionID(t), nil, nil, nil,
		&model.McpConnectionBasicCredentials{Username: "user", Password: "pass"}, nil, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	_, authorization, custom := target.observed()
	if !strings.HasPrefix(authorization, "Basic ") {
		t.Errorf("Authorization = %q, want the supplied basic credentials", authorization)
	}
	if custom != "" {
		t.Errorf("the stored header credential was still sent: %q", custom)
	}
}

// noCredentials tests the endpoint with nothing at all, which is how a stored
// connection's credentials are cleared for the test.
func TestMcpConnectionResolverClearsCredentials(t *testing.T) {
	target := newCredentialTarget(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		ID:           "stored",
		Endpoint:     target.endpoint("/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-key",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newCredentialResolver(t, store)

	yes := true
	result, err := resolver.TestMcpConnection(context.Background(), storedConnectionID(t), nil, nil, nil, nil, nil, &yes)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	_, authorization, custom := target.observed()
	if authorization != "" || custom != "" {
		t.Errorf("credentials were sent despite noCredentials: authorization=%q custom=%q", authorization, custom)
	}
}

// A stored connection with no overrides is tested as configured.
func TestMcpConnectionResolverUsesStoredCredentials(t *testing.T) {
	target := newCredentialTarget(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		ID:           "stored",
		Endpoint:     target.endpoint("/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-key",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newCredentialResolver(t, store)

	result, err := resolver.TestMcpConnection(context.Background(), storedConnectionID(t), nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	_, _, custom := target.observed()
	if custom != "stored-key" {
		t.Errorf("custom header = %q, want the stored credentials", custom)
	}
}

// Supplied client credentials are exchanged for a token against the endpoint's
// own authorization server, since a client being configured has no stored token
// endpoint yet.
func TestMcpConnectionResolverOauthClientCredentials(t *testing.T) {
	target := newCredentialTarget(t)
	resolver := newCredentialResolver(t, &fakeMcpConfigStore{})
	endpoint := target.server.URL + "/mcp"

	result, err := resolver.TestMcpConnection(context.Background(), nil, &endpoint,
		&model.McpConnectionOauthClientCredentials{
			ClientID:     "client",
			ClientSecret: "secret",
			Scopes:       graphql.OmittableOf([]string{"read"}),
		}, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	_, authorization, _ := target.observed()
	if authorization != "Bearer issued-token" {
		t.Errorf("Authorization = %q, want the issued bearer token", authorization)
	}
}

// A rejection answers the question that was asked, so it is a result rather than
// an error.
func TestMcpConnectionResolverRejectionIsAResult(t *testing.T) {
	target := newCredentialTarget(t)
	target.unauthorized = true

	resolver := newCredentialResolver(t, &fakeMcpConfigStore{})
	endpoint := target.server.URL + "/mcp"

	result, err := resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, nil,
		&model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "wrong"}, nil)
	if err != nil {
		t.Fatalf("a rejection should not be an error: %v", err)
	}
	if result.Authenticated {
		t.Fatal("expected the credentials to be reported as rejected")
	}
	if result.Message == nil || *result.Message == "" {
		t.Fatal("a rejection should carry a message")
	}

	// The message is what a user reads, so it must not carry the wrapped error
	// chain: transport framing, status lines and the word "initialize" mean
	// nothing to someone who mistyped a key.
	message := *result.Message
	for _, leak := range []string{"initialize", "response status error", "401", "calling", "sending", "\n"} {
		if strings.Contains(message, leak) {
			t.Errorf("message leaks internal detail (%q): %q", leak, message)
		}
	}
	if !strings.HasSuffix(message, ".") {
		t.Errorf("message should read as a sentence: %q", message)
	}
}

// A 403 with a challenge means the credentials were accepted but are not
// sufficient, which is a different thing to say than a rejection.
func TestMcpConnectionResolverInsufficientPermission(t *testing.T) {
	target := newCredentialTarget(t)
	target.forbidden = true

	resolver := newCredentialResolver(t, &fakeMcpConfigStore{})
	endpoint := target.server.URL + "/mcp"

	result, err := resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, nil,
		&model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "underprivileged"}, nil)
	if err != nil {
		t.Fatalf("a refusal should not be an error: %v", err)
	}
	if result.Authenticated {
		t.Fatal("expected the request to be reported as refused")
	}
	if result.Message == nil || !strings.Contains(*result.Message, "permission") {
		t.Errorf("message should say the credentials lack a permission, got %v", result.Message)
	}
}

// A connection that cannot be loaded, or is not HTTP at all, is an error with
// something a user can act on.
func TestMcpConnectionResolverUnloadableConnection(t *testing.T) {
	store := &fakeMcpConfigStore{err: fmt.Errorf("connection does not use an HTTP transport")}
	resolver := newCredentialResolver(t, store)

	_, err := resolver.TestMcpConnection(context.Background(), storedConnectionID(t), nil, nil, nil, nil, nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
}

// A completed authorization exchange supplies the token to test with, and must
// still be there afterwards so the connection can be saved with it.
func TestMcpConnectionResolverOauthAuthorizationCode(t *testing.T) {
	target := newCredentialTarget(t)

	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()

	ctx := context.Background()
	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{
		ClientID: "client",
		TokenURL: target.server.URL + "/token",
	})
	if err != nil {
		t.Fatalf("Store exchange: %v", err)
	}
	if err := exchanges.Complete(ctx, exchangeID, &oauth2.Token{
		AccessToken: "exchanged-token",
		TokenType:   "Bearer",
		Expiry:      time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("Complete exchange: %v", err)
	}

	resolver := newCredentialResolverWithExchanges(t, &fakeMcpConfigStore{}, exchanges)
	endpoint := target.server.URL + "/mcp"

	result, err := resolver.TestMcpConnection(ctx, nil, &endpoint, nil,
		&model.McpConnectionOauthAuthorizationCodeCredentials{ExchangeID: exchangeID}, nil, nil, nil)
	if err != nil {
		t.Fatalf("TestMcpConnection: %v", err)
	}
	if !result.Authenticated {
		t.Fatalf("expected success, got message %v", result.Message)
	}

	_, authorization, _ := target.observed()
	if authorization != "Bearer exchanged-token" {
		t.Errorf("Authorization = %q, want the token from the exchange", authorization)
	}

	// The exchange is read, not consumed: the caller still needs it to save the
	// connection.
	if _, _, err := exchanges.Consume(ctx, exchangeID); err != nil {
		t.Errorf("the test consumed the exchange, so the connection cannot be saved: %v", err)
	}
}

// Testing with an exchange whose token has expired does not renew it: that
// would spend the refresh token the exchange holds, which the connection is
// saved with.
func TestMcpConnectionResolverDoesNotRenewAnExchangesToken(t *testing.T) {
	target := newCredentialTarget(t)

	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()

	ctx := context.Background()
	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{
		ClientID: "client",
		TokenURL: target.server.URL + "/token",
	})
	if err != nil {
		t.Fatalf("Store exchange: %v", err)
	}
	if err := exchanges.Complete(ctx, exchangeID, &oauth2.Token{
		AccessToken:  "expired-token",
		TokenType:    "Bearer",
		RefreshToken: "exchange-refresh",
		Expiry:       time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("Complete exchange: %v", err)
	}

	resolver := newCredentialResolverWithExchanges(t, &fakeMcpConfigStore{}, exchanges)
	endpoint := target.server.URL + "/mcp"
	result, err := resolver.TestMcpConnection(ctx, nil, &endpoint, nil,
		&model.McpConnectionOauthAuthorizationCodeCredentials{ExchangeID: exchangeID}, nil, nil, nil)
	if err == nil && result.Authenticated {
		t.Fatal("a test with an expired token authenticated")
	}

	paths, _, _ := target.observed()
	if n := paths["/token"]; n != 0 {
		t.Errorf("the token endpoint was called %d times", n)
	}
	_, token, err := exchanges.Consume(ctx, exchangeID)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if token.RefreshToken != "exchange-refresh" {
		t.Errorf("the exchange's refresh token is %q, want it unchanged", token.RefreshToken)
	}
}

// An exchange that failed with no message, as a denial without an
// error_description does, reads as failed, not as authenticated.
func TestAnExchangeFailedWithNoMessageIsNotAuthenticated(t *testing.T) {
	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()
	ctx := context.Background()
	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{ClientID: "client"})
	if err != nil {
		t.Fatal(err)
	}
	if err := exchanges.Fail(ctx, exchangeID, ""); err != nil {
		t.Fatal(err)
	}

	resolver := newCredentialResolverWithExchanges(t, &fakeMcpConfigStore{}, exchanges)
	result, err := resolver.OauthExchangeResult(ctx, exchangeID)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Completed || result.Authenticated || result.Message == nil || *result.Message == "" {
		t.Errorf("result = %+v, want completed, not authenticated, with a message", result)
	}
}

// An exchange that has not completed has no token to test with.
func TestMcpConnectionResolverIncompleteAuthorizationCode(t *testing.T) {
	target := newCredentialTarget(t)

	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()

	ctx := context.Background()
	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{ClientID: "client"})
	if err != nil {
		t.Fatalf("Store exchange: %v", err)
	}

	resolver := newCredentialResolverWithExchanges(t, &fakeMcpConfigStore{}, exchanges)
	endpoint := target.server.URL + "/mcp"

	_, err = resolver.TestMcpConnection(ctx, nil, &endpoint, nil,
		&model.McpConnectionOauthAuthorizationCodeCredentials{ExchangeID: exchangeID}, nil, nil, nil)
	if err == nil {
		t.Fatal("expected an error for an exchange that has not completed")
	}
}

// Shows the message a user actually sees, so the wording is reviewable.
func TestMcpConnectionResolverMessageWording(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*credentialTarget)
	}{
		{name: "rejected", configure: func(target *credentialTarget) { target.unauthorized = true }},
		{name: "insufficient", configure: func(target *credentialTarget) { target.forbidden = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := newCredentialTarget(t)
			tc.configure(target)

			resolver := newCredentialResolver(t, &fakeMcpConfigStore{})
			endpoint := target.server.URL + "/mcp"

			result, err := resolver.TestMcpConnection(context.Background(), nil, &endpoint, nil, nil, nil,
				&model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "k"}, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			t.Logf("message: %q", *result.Message)
		})
	}
}

// A test of a stored connection uses its stored credentials with whatever the
// caller replaced, so replacing anything needs configuration:write. A caller
// that can only read may still test the stored connection as it is, or a
// connection that isn't stored.
func TestReplacingAStoredConnectionsSettingsNeedsWrite(t *testing.T) {
	target := newCredentialTarget(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		ID:           "stored",
		Endpoint:     target.endpoint("/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-key",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newCredentialResolver(t, store)
	resolver.scopeChecker = authz.ContextScopeChecker{}
	readOnly := authz.WithAllowedScopes(context.Background(), authz.ScopeConfigurationRead)
	readWrite := authz.WithAllowedScopes(context.Background(), authz.ScopeConfigurationRead, authz.ScopeConfigurationWrite)
	elsewhere := target.server.URL + "/other"
	yes := true

	if _, err := resolver.TestMcpConnection(readOnly, storedConnectionID(t), &elsewhere, nil, nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "configuration:write") {
		t.Errorf("read only, replaced endpoint: err = %v, want a refusal naming configuration:write", err)
	}
	if paths, _, _ := target.observed(); paths["/other"] != 0 {
		t.Error("the replaced endpoint was called for a caller that can only read")
	}

	if result, err := resolver.TestMcpConnection(readOnly, storedConnectionID(t), nil, nil, nil, nil, nil, nil); err != nil || !result.Authenticated {
		t.Errorf("read only, stored connection as it is: %v, %v; want it tested", result, err)
	}
	if result, err := resolver.TestMcpConnection(readOnly, nil, &elsewhere, nil, nil, nil, nil, &yes); err != nil || result == nil {
		t.Errorf("read only, no stored connection: %v, %v; want it tested", result, err)
	}
	if result, err := resolver.TestMcpConnection(readWrite, storedConnectionID(t), &elsewhere, nil, nil, nil, nil, nil); err != nil || !result.Authenticated {
		t.Errorf("read and write, replaced endpoint: %v, %v; want it tested", result, err)
	}
}

// A connection's URL can't hold credentials: errors and logs repeat it, and
// basic and header credentials are given on their own.
func TestAnMcpConnectionURLCannotHoldCredentials(t *testing.T) {
	r, _ := configTestResolver(t)
	m := &mutationResolver{r}
	settings := &model.McpConnectionHTTPTransportSettings{URL: "https://user:secret@mcp.example/mcp", AuthFlow: model.McpAuthFlowNone}

	_, err := m.prepareCreateMcpConnection(context.Background(), model.NewMcpConnection{
		Name: "docs", Transport: model.McpTransportHTTP, HTTPTransport: graphql.OmittableOf(settings),
	})
	if err == nil || !strings.Contains(err.Error(), "can't hold credentials") {
		t.Errorf("create: err = %v, want the URL refused", err)
	}
	if err != nil && strings.Contains(err.Error(), "secret") {
		t.Errorf("create: the error repeats the password: %v", err)
	}
}
