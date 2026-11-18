package oauth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/oauth"
	"golang.org/x/oauth2/clientcredentials"
)

// fakeProvider is an OAuth 2.0 provider implemented as an httptest.Server.
// It responds to /authorize, /token, /device endpoints exactly per the
// relevant RFCs (6749 §4.1 / §4.4, 8628). Test cases configure it via
// per-call fields.
type fakeProvider struct {
	srv *httptest.Server

	// Device flow state. RFC 8628 requires the token endpoint to return
	// `authorization_pending` until the user approves. We do that by
	// returning the token only after pollsUntilGrant /token POSTs have
	// been observed.
	devicePolls       atomic.Int32
	pollsUntilGrant   int32
	deviceTokenIssued atomic.Bool

	// How the authorization-code token request identified itself.
	tokenClientID     atomic.Value
	tokenClientSecret atomic.Value
	tokenResource     atomic.Value
}

func (p *fakeProvider) observed(value atomic.Value) string {
	if seen, ok := value.Load().(string); ok {
		return seen
	}
	return ""
}

func newFakeProvider(t *testing.T, pollsUntilGrant int32) *fakeProvider {
	t.Helper()
	p := &fakeProvider{pollsUntilGrant: pollsUntilGrant}
	mux := http.NewServeMux()

	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "dev-code-xyz",
			"user_code":        "ABCD-EFGH",
			"verification_uri": p.srv.URL + "/activate",
			"expires_in":       60,
			"interval":         1,
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		grantType := r.PostForm.Get("grant_type")
		w.Header().Set("Content-Type", "application/json")

		switch grantType {
		case "authorization_code":
			// Record how the client authenticated, both header and body forms.
			if user, secret, ok := r.BasicAuth(); ok {
				p.tokenClientID.Store(user)
				p.tokenClientSecret.Store(secret)
			} else {
				p.tokenClientID.Store(r.PostForm.Get("client_id"))
				p.tokenClientSecret.Store(r.PostForm.Get("client_secret"))
			}
			p.tokenResource.Store(r.PostForm.Get("resource"))

			// PKCE verifier comes through as code_verifier.
			if r.PostForm.Get("code") != "test-auth-code" {
				http.Error(w, "bad code", http.StatusBadRequest)
				return
			}
			if r.PostForm.Get("code_verifier") == "" {
				http.Error(w, "missing PKCE verifier", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "ac-access-token",
				"refresh_token": "ac-refresh-token",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "client_credentials":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "cc-access-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "urn:ietf:params:oauth:grant-type:device_code":
			n := p.devicePolls.Add(1)
			if n < p.pollsUntilGrant {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "authorization_pending"})
				return
			}
			p.deviceTokenIssued.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "dev-access-token",
				"refresh_token": "dev-refresh-token",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		default:
			http.Error(w, "unknown grant_type", http.StatusBadRequest)
		}
	})

	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func TestOAuth_AuthorizationCodeFlow(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)

	store := oauth.NewMemExchangeStore()
	defer store.Close()

	// Begin: simulate what particle.BeginAuthCodeExchange does.
	pkce, err := oauth.GeneratePKCECode()
	if err != nil {
		t.Fatal(err)
	}
	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: pkce,
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "test-client",
		ClientSecret: "test-secret",
		Scopes:       []string{"read", "write"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Provider redirects back to mesh's /oauth/callback with state=exchangeID, code=...
	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", exchangeID, "", "", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}

	state, errMsg, err := store.Status(ctx, exchangeID)
	if err != nil {
		t.Fatal(err)
	}
	if state != oauth.ExchangeCompleted {
		t.Fatalf("status: state=%v errMsg=%q, want completed", state, errMsg)
	}

	// Consume should return the token bundle.
	clientInfo, token, err := store.Consume(ctx, exchangeID)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if clientInfo.ClientID != "test-client" {
		t.Errorf("ClientID = %q, want test-client", clientInfo.ClientID)
	}
	if token.AccessToken != "ac-access-token" {
		t.Errorf("AccessToken = %q, want ac-access-token", token.AccessToken)
	}
	if token.RefreshToken != "ac-refresh-token" {
		t.Errorf("RefreshToken = %q, want ac-refresh-token", token.RefreshToken)
	}

	// Second Consume on the same ID should fail (exchange was deleted).
	if _, _, err := store.Consume(ctx, exchangeID); err == nil {
		t.Error("expected second Consume to fail")
	}
}

// A denial with no error_description is still a failure: the exchange is
// failed, not read as completed, with the error code as its message.
func TestADenialWithNoDescriptionFailsTheExchange(t *testing.T) {
	ctx := context.Background()
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "dummy-verifier", ClientID: "test-client"})
	if err != nil {
		t.Fatal(err)
	}
	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "", exchangeID, "access_denied", "", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}
	if state, message, err := store.Status(ctx, exchangeID); err != nil || state != oauth.ExchangeFailed || message != "access_denied" {
		t.Fatalf("state = %v, %q, %v; want failed with access_denied", state, message, err)
	}
}

// A failed exchange is refused by Consume with its failure, and with an error
// that says so when the failure has no message.
func TestConsumeRefusesAFailedExchange(t *testing.T) {
	ctx := context.Background()
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	for _, message := range []string{"access_denied: the user said no", ""} {
		exchangeID, err := store.Store(ctx, &oauth.Exchange{ClientID: "test-client"})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Fail(ctx, exchangeID, message); err != nil {
			t.Fatal(err)
		}
		_, _, err = store.Consume(ctx, exchangeID)
		if err == nil || err.Error() == "" || (message != "" && err.Error() != message) {
			t.Errorf("Consume of an exchange failed with %q gave %v", message, err)
		}
	}
}

func TestOAuth_AuthorizationCodeFlow_ProviderError(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: "dummy-verifier",
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "test-client",
	})
	if err != nil {
		t.Fatal(err)
	}

	// User denied — provider redirects back with error params, no code.
	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "", exchangeID, "access_denied", "user denied", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}
	state, errMsg, err := store.Status(ctx, exchangeID)
	if err != nil {
		t.Fatal(err)
	}
	if state != oauth.ExchangeFailed {
		t.Fatalf("state = %v, want failed", state)
	}
	if !strings.Contains(errMsg, "user denied") {
		t.Errorf("errMsg = %q, want it to contain 'user denied'", errMsg)
	}

	if _, _, err := store.Consume(ctx, exchangeID); err == nil {
		t.Error("Consume on failed exchange should error")
	}
}

func TestOAuth_DeviceFlow(t *testing.T) {
	ctx := context.Background()
	// Set pollsUntilGrant to 2 so we exercise the authorization_pending
	// loop at least once.
	provider := newFakeProvider(t, 2)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	info, err := oauth.BeginDeviceAuthorization(ctx, http.DefaultClient, store, &oauth.DeviceAuthRequest{
		TokenURL:      provider.srv.URL + "/token",
		DeviceAuthURL: provider.srv.URL + "/device",
		ClientID:      "test-client",
		ClientSecret:  "test-secret",
		Scopes:        []string{"read"},
	})
	if err != nil {
		t.Fatalf("BeginDeviceAuthorization: %v", err)
	}
	if info.UserCode != "ABCD-EFGH" {
		t.Errorf("UserCode = %q, want ABCD-EFGH", info.UserCode)
	}
	if !strings.HasSuffix(info.VerificationURI, "/activate") {
		t.Errorf("VerificationURI = %q", info.VerificationURI)
	}

	// Poll the store until READY or timeout.
	deadline := time.Now().Add(15 * time.Second)
	for {
		state, errMsg, err := store.Status(ctx, info.ExchangeID)
		if err != nil {
			t.Fatal(err)
		}
		if state != oauth.ExchangePending {
			if state == oauth.ExchangeFailed {
				t.Fatalf("device flow failed: %s", errMsg)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("device flow did not complete within deadline")
		}
		time.Sleep(200 * time.Millisecond)
	}

	if !provider.deviceTokenIssued.Load() {
		t.Error("provider did not issue device token")
	}
	if provider.devicePolls.Load() < 2 {
		t.Errorf("expected at least 2 token polls (authorization_pending then grant), got %d", provider.devicePolls.Load())
	}

	_, token, err := store.Consume(ctx, info.ExchangeID)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if token.AccessToken != "dev-access-token" {
		t.Errorf("AccessToken = %q, want dev-access-token", token.AccessToken)
	}
}

// TestOAuth_ClientCredentialsFlow exercises a synchronous client-credentials
// grant via golang.org/x/oauth2/clientcredentials — the same path
// pkg/particle.FetchClientCredentialsToken takes.
func TestOAuth_ClientCredentialsFlow(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)

	cfg := &clientcredentials.Config{
		ClientID:     "test-client",
		ClientSecret: "test-secret",
		TokenURL:     provider.srv.URL + "/token",
		Scopes:       []string{"read"},
	}
	tok, err := cfg.Token(ctx)
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if tok.AccessToken != "cc-access-token" {
		t.Errorf("AccessToken = %q, want cc-access-token", tok.AccessToken)
	}
}

// TestOAuth_SingleCallbackPath confirms the design intent: a single shared
// store + single callback path can resolve exchanges started by different
// subsystems (here simulated as two independent Store calls with different
// "owners" represented by the TokenURL).
func TestOAuth_SingleCallbackPath(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	// Two pending exchanges in the same store. In production one would be
	// initiated by MCP, the other by particle — same callback handler
	// resolves both.
	idMCP, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: "mcp-verifier",
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "mcp-client",
	})
	if err != nil {
		t.Fatal(err)
	}
	idPart, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: "part-verifier",
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "part-client",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Each provider redirect carries its own state token.
	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", idMCP, "", "", ""); err != nil {
		t.Fatalf("complete mcp: %v", err)
	}
	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", idPart, "", "", ""); err != nil {
		t.Fatalf("complete particle: %v", err)
	}

	mcpClient, _, err := store.Consume(ctx, idMCP)
	if err != nil {
		t.Fatalf("consume mcp: %v", err)
	}
	if mcpClient.ClientID != "mcp-client" {
		t.Errorf("MCP ClientID = %q", mcpClient.ClientID)
	}
	partClient, _, err := store.Consume(ctx, idPart)
	if err != nil {
		t.Fatalf("consume particle: %v", err)
	}
	if partClient.ClientID != "part-client" {
		t.Errorf("particle ClientID = %q", partClient.ClientID)
	}
}

// TestOAuth_IssuerValidation covers the RFC 9207 section 2.4 table: a present
// iss is always compared against the recorded issuer, and an absent one is only
// an error when the authorization server advertised that it sends the parameter.
func TestOAuth_IssuerValidation(t *testing.T) {
	const issuer = "https://as.example.com"

	cases := []struct {
		name          string
		issuer        string
		issSupported  bool
		iss           string
		wantCompleted bool
	}{
		{name: "matching iss", issuer: issuer, issSupported: true, iss: issuer, wantCompleted: true},
		{name: "mismatched iss", issuer: issuer, issSupported: true, iss: "https://evil.example.com"},
		{name: "absent iss when advertised", issuer: issuer, issSupported: true, iss: ""},
		{name: "absent iss when not advertised", issuer: issuer, issSupported: false, iss: "", wantCompleted: true},
		// A flow that never discovered an issuer has nothing authentic to
		// compare against, so it proceeds as before.
		{name: "no recorded issuer", issuer: "", iss: "https://anything.example.com", wantCompleted: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			provider := newFakeProvider(t, 0)
			store := oauth.NewMemExchangeStore()
			defer store.Close()

			pkce, err := oauth.GeneratePKCECode()
			if err != nil {
				t.Fatal(err)
			}
			exchangeID, err := store.Store(ctx, &oauth.Exchange{
				CodeVerifier:          pkce,
				TokenURL:              provider.srv.URL + "/token",
				ClientID:              "test-client",
				ClientSecret:          "test-secret",
				Issuer:                tc.issuer,
				IssParameterSupported: tc.issSupported,
				Resource:              "https://mcp.example.com/mcp",
			})
			if err != nil {
				t.Fatal(err)
			}

			err = oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", exchangeID, "", "", tc.iss)
			if tc.wantCompleted {
				if err != nil {
					t.Fatalf("expected the exchange to proceed, got %v", err)
				}
				if _, _, err := store.Consume(ctx, exchangeID); err != nil {
					t.Errorf("Consume after a valid issuer: %v", err)
				}
				return
			}

			if err == nil {
				t.Fatal("expected the exchange to be rejected")
			}
			state, errMsg, statusErr := store.Status(ctx, exchangeID)
			if statusErr != nil {
				t.Fatal(statusErr)
			}
			if state != oauth.ExchangeFailed || errMsg == "" {
				t.Errorf("exchange should be marked failed, got state=%v errMsg=%q", state, errMsg)
			}
		})
	}
}

// An error response from a mismatched issuer must not be acted on either.
func TestOAuth_IssuerValidatedBeforeErrorResponse(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		TokenURL: provider.srv.URL + "/token",
		ClientID: "test-client",
		Issuer:   "https://as.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}

	err = oauth.CompleteAuthorizationCodeExchange(
		ctx, http.DefaultClient, store, "", exchangeID, "access_denied", "attacker supplied description", "https://evil.example.com")
	if err == nil {
		t.Fatal("expected rejection of an error response from the wrong issuer")
	}

	_, errMsg, statusErr := store.Status(ctx, exchangeID)
	if statusErr != nil {
		t.Fatal(statusErr)
	}
	if strings.Contains(errMsg, "attacker supplied description") {
		t.Errorf("error description from an unverified issuer was surfaced: %q", errMsg)
	}
}

// A confidential client authenticates the token request with its secret, and the
// token request includes the resource parameter.
func TestOAuth_AuthorizationCodeWithClientSecret(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)

	store := oauth.NewMemExchangeStore()
	defer store.Close()

	pkce, err := oauth.GeneratePKCECode()
	if err != nil {
		t.Fatal(err)
	}
	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: pkce,
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "confidential-client",
		ClientSecret: "the-secret",
		Resource:     "https://mcp.example.com/mcp",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", exchangeID, "", "", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}

	if got := provider.observed(provider.tokenClientID); got != "confidential-client" {
		t.Errorf("token request client id = %q", got)
	}
	if got := provider.observed(provider.tokenClientSecret); got != "the-secret" {
		t.Errorf("token request client secret = %q, want the stored secret", got)
	}
	if got := provider.observed(provider.tokenResource); got != "https://mcp.example.com/mcp" {
		t.Errorf("token request resource = %q, want the audience binding", got)
	}

	// The client info the caller stores carries the secret forward, so a later
	// refresh can authenticate too.
	clientInfo, token, err := store.Consume(ctx, exchangeID)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if clientInfo.ClientSecret != "the-secret" {
		t.Errorf("consumed client secret = %q", clientInfo.ClientSecret)
	}
	if token.AccessToken == "" {
		t.Error("no access token")
	}
}

// A public client sends no secret, and PKCE alone carries the exchange.
func TestOAuth_AuthorizationCodeWithoutClientSecret(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)

	store := oauth.NewMemExchangeStore()
	defer store.Close()

	pkce, err := oauth.GeneratePKCECode()
	if err != nil {
		t.Fatal(err)
	}
	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier: pkce,
		TokenURL:     provider.srv.URL + "/token",
		ClientID:     "public-client",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", exchangeID, "", "", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}

	if got := provider.observed(provider.tokenClientSecret); got != "" {
		t.Errorf("token request sent a secret %q for a public client", got)
	}
}

// An advertised token endpoint auth method decides how credentials are sent,
// instead of leaving it to a probe-and-retry.
func TestTokenEndpointAuthStyle(t *testing.T) {
	cases := []struct {
		method string
		want   oauth2.AuthStyle
	}{
		{method: "client_secret_post", want: oauth2.AuthStyleInParams},
		{method: "client_secret_basic", want: oauth2.AuthStyleInHeader},
		{method: "none", want: oauth2.AuthStyleInParams},
		{method: "", want: oauth2.AuthStyleAutoDetect},
		{method: "private_key_jwt", want: oauth2.AuthStyleAutoDetect},
	}
	for _, tc := range cases {
		if got := oauth.TokenEndpointAuthStyle(tc.method); got != tc.want {
			t.Errorf("TokenEndpointAuthStyle(%q) = %v, want %v", tc.method, got, tc.want)
		}
	}
}

// OAuth 2.1 prefers the body form, so that is taken when a server offers both.
func TestPreferredTokenEndpointAuthMethod(t *testing.T) {
	cases := []struct {
		name      string
		supported []string
		want      string
	}{
		{name: "both offered", supported: []string{"client_secret_basic", "client_secret_post"}, want: "client_secret_post"},
		{name: "only basic", supported: []string{"client_secret_basic"}, want: "client_secret_basic"},
		{name: "none advertised", supported: nil, want: ""},
		{name: "only unsupported forms", supported: []string{"private_key_jwt", "tls_client_auth"}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := oauth.PreferredTokenEndpointAuthMethod(tc.supported); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The method recorded on the exchange is honoured on the token request, and
// carried into the client info so a later refresh sends credentials the same way.
func TestOAuth_AuthorizationCodeHonoursAdvertisedAuthMethod(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)

	store := oauth.NewMemExchangeStore()
	defer store.Close()

	pkce, err := oauth.GeneratePKCECode()
	if err != nil {
		t.Fatal(err)
	}
	exchangeID, err := store.Store(ctx, &oauth.Exchange{
		CodeVerifier:            pkce,
		TokenURL:                provider.srv.URL + "/token",
		ClientID:                "confidential-client",
		ClientSecret:            "the-secret",
		TokenEndpointAuthMethod: "client_secret_post",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "test-auth-code", exchangeID, "", "", ""); err != nil {
		t.Fatalf("CompleteAuthorizationCodeExchange: %v", err)
	}

	// client_secret_post puts the credentials in the body, not a Basic header.
	if got := provider.observed(provider.tokenClientSecret); got != "the-secret" {
		t.Errorf("token request client secret = %q", got)
	}

	clientInfo, _, err := store.Consume(ctx, exchangeID)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if clientInfo.TokenEndpointAuthMethod != "client_secret_post" {
		t.Errorf("client info auth method = %q, want it carried forward for refreshes", clientInfo.TokenEndpointAuthMethod)
	}
}

// countingTransport serves requests with a handler, in memory, and counts
// them.
type countingTransport struct {
	handler  http.Handler
	requests atomic.Int32
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.requests.Add(1)
	recorder := httptest.NewRecorder()
	c.handler.ServeHTTP(recorder, r)
	return recorder.Result(), nil
}

// The token endpoints are named by whoever configures a flow, so every
// request is made with the client the caller gives, which can keep them away
// from internal addresses.
func TestOAuth_RequestsUseTheGivenClient(t *testing.T) {
	// The provider's server listens on a real socket, so it starts outside the
	// bubble; the client reaches its handler in memory.
	provider := newFakeProvider(t, 2)
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		store := oauth.NewMemExchangeStore()
		defer store.Close()

		codeTransport := &countingTransport{handler: provider.srv.Config.Handler}
		exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "v", TokenURL: provider.srv.URL + "/token", ClientID: "c"})
		if err != nil {
			t.Fatal(err)
		}
		if err := oauth.CompleteAuthorizationCodeExchange(ctx, &http.Client{Transport: codeTransport}, store, "test-auth-code", exchangeID, "", "", ""); err != nil {
			t.Fatal(err)
		}
		if n := codeTransport.requests.Load(); n != 1 {
			t.Errorf("code exchange made %d requests through the client, want 1", n)
		}

		deviceTransport := &countingTransport{handler: provider.srv.Config.Handler}
		info, err := oauth.BeginDeviceAuthorization(ctx, &http.Client{Transport: deviceTransport}, store, &oauth.DeviceAuthRequest{
			TokenURL: provider.srv.URL + "/token", DeviceAuthURL: provider.srv.URL + "/device", ClientID: "c",
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		state, errMsg, err := store.Status(ctx, info.ExchangeID)
		if err != nil || state != oauth.ExchangeCompleted {
			t.Fatalf("device flow: state %v, error %q, %v; want it complete", state, errMsg, err)
		}
		if n := deviceTransport.requests.Load(); n != 1+provider.devicePolls.Load() {
			t.Errorf("device flow made %d requests through the client, want the authorization request and %d polls", n, provider.devicePolls.Load())
		}
	})
}

// A response that isn't an OAuth error, such as a page from an internal
// service, stays out of the error.
func TestOAuth_AnErrorLeavesOutTheResponseBody(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal admin page: db password hunter2", http.StatusInternalServerError)
	}))
	defer srv.Close()
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "v", TokenURL: srv.URL, ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	err = oauth.CompleteAuthorizationCodeExchange(ctx, http.DefaultClient, store, "code", exchangeID, "", "", "")
	if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "500") {
		t.Errorf("code exchange: err = %v, want the status without the body", err)
	}

	_, err = oauth.BeginDeviceAuthorization(ctx, http.DefaultClient, store, &oauth.DeviceAuthRequest{
		TokenURL: srv.URL, DeviceAuthURL: srv.URL, ClientID: "c",
	})
	if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "500") {
		t.Errorf("device authorization: err = %v, want the status without the body", err)
	}
}

// The callback completes an exchange with no database: the exchange store
// holds everything it reads and writes.
func TestTheCallbackCompletesAnExchange(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "v", TokenURL: provider.srv.URL + "/token", ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	oauth.NewCallbackHandler(store, http.DefaultClient).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "/oauth/callback?code=test-auth-code&state="+exchangeID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	state, errMsg, err := store.Status(ctx, exchangeID)
	if err != nil || state != oauth.ExchangeCompleted {
		t.Errorf("state %v, error %q, %v; want the exchange completed", state, errMsg, err)
	}
}

// A provider using form_post sends the parameters in a URL-encoded body.
func TestTheCallbackAcceptsFormPost(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "v", TokenURL: provider.srv.URL + "/token", ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/oauth/callback", strings.NewReader("code=test-auth-code&state="+exchangeID))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	oauth.NewCallbackHandler(store, http.DefaultClient).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	state, errMsg, err := store.Status(ctx, exchangeID)
	if err != nil || state != oauth.ExchangeCompleted {
		t.Errorf("state %v, error %q, %v; want the exchange completed", state, errMsg, err)
	}
}

// Anyone can call the callback, so a form_post body over 64 KB fails it.
func TestTheCallbackRefusesALargeBody(t *testing.T) {
	ctx := context.Background()
	provider := newFakeProvider(t, 0)
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	exchangeID, err := store.Store(ctx, &oauth.Exchange{CodeVerifier: "v", TokenURL: provider.srv.URL + "/token", ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	body := "code=test-auth-code&state=" + exchangeID + "&padding=" + strings.Repeat("a", 64<<10)
	r := httptest.NewRequest(http.MethodPost, "/oauth/callback", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	oauth.NewCallbackHandler(store, http.DefaultClient).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status %d, want %d", w.Code, http.StatusBadRequest)
	}
	if state, _, err := store.Status(ctx, exchangeID); err != nil || state != oauth.ExchangePending {
		t.Errorf("state %v, %v; want the exchange left pending", state, err)
	}
}

// bodyReadRecorder is a request body that records whether it was read.
type bodyReadRecorder struct{ read bool }

func (b *bodyReadRecorder) Read([]byte) (int, error) {
	b.read = true
	return 0, io.EOF
}

// Anyone can call the callback, so it never reads a multipart body.
func TestTheCallbackDoesNotReadAMultipartBody(t *testing.T) {
	store := oauth.NewMemExchangeStore()
	defer store.Close()

	body := &bodyReadRecorder{}
	r := httptest.NewRequest(http.MethodPost, "/oauth/callback", body)
	r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	w := httptest.NewRecorder()
	oauth.NewCallbackHandler(store, http.DefaultClient).ServeHTTP(w, r)
	if body.read {
		t.Error("the callback read the multipart body")
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("status %d, want %d for a callback with no state", w.Code, http.StatusBadRequest)
	}
}
