// Package credentialtest checks that an implementation of credential.Service
// behaves as the interface says.
package credentialtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/credential"
)

// Open returns a new, empty service that calls token endpoints with
// httpClient. It is called inside a synctest bubble.
type Open func(t *testing.T, httpClient *http.Client) credential.Service

// Run runs every check against the services open returns.
func Run(t *testing.T, open Open) {
	tests := []struct {
		name string
		run  func(t *testing.T, c *check)
	}{
		{"a stored credential is described and its secrets read", testPutDescribeSecret},
		{"a missing credential or secret is not found", testNotFound},
		{"putting the same method keeps secrets it is not given", testSameMethodKeepsSecrets},
		{"changing the method drops the old secrets", testMethodChangeDropsSecrets},
		{"an owner's credentials are listed by name", testList},
		{"a credential is deleted alone or with its owner", testDelete},
		{"a current access token is handed out as stored", testCurrentToken},
		{"an OAuth grant's tokens are not read as secrets", testTokensAreNotSecrets},
		{"an expiring access token is renewed and the new refresh token kept", testRenewal},
		{"a rejected access token is renewed", testRejected},
		{"a rejection of an old token is ignored", testStaleRejection},
		{"a refused grant has to be authorized again", testRefusedGrant},
		{"a grant without a refresh token has to be authorized again", testNoRefreshToken},
		{"a client credentials token is minted and reused", testClientCredentials},
		{"callers waiting on one renewal share it", testSharedRenewal},
		{"a new grant drops the tokens of the old one", testNewGrantDropsTokens},
		{"the same grant keeps its tokens", testSameGrantKeepsTokens},
		{"a renewal keeps the current token of a credential replaced while it ran", testReplacedWithACurrentToken},
		{"a renewal starts again from a credential replaced while it ran", testReplacedWithAnExpiredToken},
		{"a renewal is stored after the caller that started it is cancelled", testRenewalOutlivesItsCaller},
		{"signing keys get a new key on schedule and drop old ones", testSigningKeysOnSchedule},
		{"signing keys rotate on demand, keeping or dropping the old key", testSigningKeysRotated},
		{"signing key sets are listed", testSigningKeySetsListed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				endpoint := newTokenEndpoint()
				c := &check{
					t:        t,
					ctx:      context.Background(),
					endpoint: endpoint,
					service:  open(t, &http.Client{Transport: endpoint}),
				}
				test.run(t, c)
			})
		})
	}
}

type check struct {
	t        *testing.T
	ctx      context.Context
	endpoint *tokenEndpoint
	service  credential.Service
}

var (
	connection = credential.Owner{Kind: "connection", ID: "conn_1"}
	other      = credential.Owner{Kind: "connection", ID: "conn_2"}
	basicKey   = credential.Key{Owner: connection, Name: "basic"}
	oauthKey   = credential.Key{Owner: connection, Name: "oauth"}
)

func (c *check) put(key credential.Key, cred *credential.Credential) {
	c.t.Helper()
	if err := c.service.Put(c.ctx, key, cred); err != nil {
		c.t.Fatalf("Put %v: %v", key, err)
	}
}

func (c *check) secret(key credential.Key, role credential.SecretRole) string {
	c.t.Helper()
	value, err := c.service.Secret(c.ctx, key, role)
	if err != nil {
		c.t.Fatalf("Secret %v %s: %v", key, role, err)
	}
	return string(value)
}

func (c *check) token() *oauth2.Token {
	c.t.Helper()
	token, err := c.service.AccessToken(c.ctx, oauthKey)
	if err != nil {
		c.t.Fatalf("AccessToken: %v", err)
	}
	return token
}

func basic(password string) *credential.Credential {
	return &credential.Credential{
		Method:   "basic",
		Metadata: json.RawMessage(`{"username":"ada"}`),
		Secrets:  map[credential.SecretRole][]byte{credential.SecretRolePassword: []byte(password)},
	}
}

// authorized is an authorization code credential with a token that expires
// in expiresIn.
func authorized(expiresIn time.Duration) *credential.Credential {
	return &credential.Credential{
		Method: "oauth",
		OAuth: &credential.OAuth{
			Grant:    credential.GrantTypeAuthorizationCode,
			TokenURL: "https://auth.example/token",
			ClientID: "client",
		},
		Secrets: map[credential.SecretRole][]byte{credential.SecretRoleClientSecret: []byte("shh")},
		Token: &oauth2.Token{
			AccessToken:  "first",
			TokenType:    "Bearer",
			RefreshToken: "refresh-0",
			Expiry:       time.Now().Add(expiresIn),
		},
	}
}

func testPutDescribeSecret(t *testing.T, c *check) {
	c.put(basicKey, basic("pw"))
	d, err := c.service.Describe(c.ctx, basicKey)
	if err != nil {
		t.Fatal(err)
	}
	if d.Key != basicKey || d.Method != "basic" || string(d.Metadata) != `{"username":"ada"}` || d.OAuth != nil {
		t.Errorf("description = %+v", d)
	}
	if !d.HasSecret(credential.SecretRolePassword) || len(d.Roles) != 1 {
		t.Errorf("roles = %v, want just the password", d.Roles)
	}
	if got := c.secret(basicKey, credential.SecretRolePassword); got != "pw" {
		t.Errorf("password = %q", got)
	}
}

func testNotFound(t *testing.T, c *check) {
	if _, err := c.service.Describe(c.ctx, basicKey); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("Describe of nothing: %v", err)
	}
	if _, err := c.service.Secret(c.ctx, basicKey, credential.SecretRolePassword); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("Secret of nothing: %v", err)
	}
	c.put(basicKey, basic("pw"))
	if _, err := c.service.Secret(c.ctx, basicKey, credential.SecretRoleKey); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("Secret of an unset role: %v", err)
	}
}

func testSameMethodKeepsSecrets(t *testing.T, c *check) {
	c.put(basicKey, basic("pw"))
	c.put(basicKey, &credential.Credential{Method: "basic", Metadata: json.RawMessage(`{"username":"bob"}`)})
	if got := c.secret(basicKey, credential.SecretRolePassword); got != "pw" {
		t.Errorf("password = %q, want the one kept", got)
	}
	d, err := c.service.Describe(c.ctx, basicKey)
	if err != nil {
		t.Fatal(err)
	}
	if string(d.Metadata) != `{"username":"bob"}` {
		t.Errorf("metadata = %s, want the new one", d.Metadata)
	}
}

func testMethodChangeDropsSecrets(t *testing.T, c *check) {
	c.put(basicKey, basic("pw"))
	c.put(basicKey, &credential.Credential{
		Method:  "header",
		Secrets: map[credential.SecretRole][]byte{credential.SecretRoleValue: []byte("v")},
	})
	if _, err := c.service.Secret(c.ctx, basicKey, credential.SecretRolePassword); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("the password survived a change of method: %v", err)
	}
	if got := c.secret(basicKey, credential.SecretRoleValue); got != "v" {
		t.Errorf("value = %q", got)
	}
}

func testList(t *testing.T, c *check) {
	c.put(credential.Key{Owner: connection, Name: "b"}, basic("1"))
	c.put(credential.Key{Owner: connection, Name: "a"}, basic("2"))
	c.put(credential.Key{Owner: other, Name: "c"}, basic("3"))
	listed, err := c.service.List(c.ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].Key.Name != "a" || listed[1].Key.Name != "b" {
		t.Errorf("listed %d credentials: %+v", len(listed), listed)
	}
}

func testDelete(t *testing.T, c *check) {
	c.put(credential.Key{Owner: connection, Name: "a"}, basic("1"))
	c.put(credential.Key{Owner: connection, Name: "b"}, basic("2"))
	c.put(credential.Key{Owner: other, Name: "c"}, basic("3"))

	if err := c.service.Delete(c.ctx, credential.Key{Owner: connection, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.service.Describe(c.ctx, credential.Key{Owner: connection, Name: "a"}); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("a deleted credential: %v", err)
	}
	if err := c.service.Delete(c.ctx, credential.Key{Owner: connection, Name: "a"}); err != nil {
		t.Errorf("deleting it again: %v", err)
	}

	if err := c.service.DeleteOwner(c.ctx, connection); err != nil {
		t.Fatal(err)
	}
	if listed, _ := c.service.List(c.ctx, connection); len(listed) != 0 {
		t.Errorf("the owner still has %d credentials", len(listed))
	}
	if got := c.secret(credential.Key{Owner: other, Name: "c"}, credential.SecretRolePassword); got != "3" {
		t.Errorf("another owner's credential: %q", got)
	}
}

func testCurrentToken(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	token := c.token()
	if token.AccessToken != "first" || token.TokenType != "Bearer" || token.RefreshToken != "" {
		t.Errorf("token = %+v, want the stored one without its refresh token", token)
	}
	if c.endpoint.calls() != 0 {
		t.Errorf("the token endpoint was called %d times", c.endpoint.calls())
	}
	d, err := c.service.Describe(c.ctx, oauthKey)
	if err != nil {
		t.Fatal(err)
	}
	if d.OAuth == nil || d.OAuth.ClientID != "client" || !d.HasSecret(credential.SecretRoleRefreshToken) {
		t.Errorf("description = %+v", d)
	}
}

func testTokensAreNotSecrets(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	for _, role := range []credential.SecretRole{credential.SecretRoleAccessToken, credential.SecretRoleRefreshToken} {
		if value, err := c.service.Secret(c.ctx, oauthKey, role); err == nil {
			t.Errorf("Secret %s = %q, want an error", role, value)
		}
	}
	if got := c.secret(oauthKey, credential.SecretRoleClientSecret); got != "shh" {
		t.Errorf("client secret = %q", got)
	}
}

func testRenewal(t *testing.T, c *check) {
	c.endpoint.rotate = true
	c.put(oauthKey, authorized(time.Hour))
	time.Sleep(time.Hour - 10*time.Second)

	token := c.token()
	if token.AccessToken != "access-1" {
		t.Fatalf("token = %q, want a renewed one", token.AccessToken)
	}
	if got := c.endpoint.lastRefreshToken(); got != "refresh-0" {
		t.Errorf("renewed with refresh token %q", got)
	}
	if got := c.endpoint.lastClientSecret(); got != "shh" {
		t.Errorf("renewed with client secret %q", got)
	}
	if again := c.token(); again.AccessToken != "access-1" {
		t.Errorf("second call got %q, want the renewed token reused", again.AccessToken)
	}

	time.Sleep(time.Hour)
	if token := c.token(); token.AccessToken != "access-2" {
		t.Fatalf("token = %q", token.AccessToken)
	}
	if got := c.endpoint.lastRefreshToken(); got != "refresh-1" {
		t.Errorf("renewed with refresh token %q, want the rotated one", got)
	}
}

func testRejected(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	if err := c.service.Rejected(c.ctx, oauthKey, "first"); err != nil {
		t.Fatal(err)
	}
	if token := c.token(); token.AccessToken != "access-1" {
		t.Errorf("token = %q, want a renewed one", token.AccessToken)
	}
}

func testStaleRejection(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	if err := c.service.Rejected(c.ctx, oauthKey, "older"); err != nil {
		t.Fatal(err)
	}
	if token := c.token(); token.AccessToken != "first" {
		t.Errorf("token = %q, want the stored one kept", token.AccessToken)
	}
}

func testRefusedGrant(t *testing.T, c *check) {
	c.endpoint.refuse = true
	c.put(oauthKey, authorized(0))
	if _, err := c.service.AccessToken(c.ctx, oauthKey); !errors.Is(err, credential.ErrReauthorize) {
		t.Errorf("err = %v, want ErrReauthorize", err)
	}
}

func testNoRefreshToken(t *testing.T, c *check) {
	cred := authorized(0)
	cred.Token.RefreshToken = ""
	c.put(oauthKey, cred)
	if _, err := c.service.AccessToken(c.ctx, oauthKey); !errors.Is(err, credential.ErrReauthorize) {
		t.Errorf("err = %v, want ErrReauthorize", err)
	}
}

func testClientCredentials(t *testing.T, c *check) {
	c.put(oauthKey, &credential.Credential{
		Method: "oauth",
		OAuth: &credential.OAuth{
			Grant:    credential.GrantTypeClientCredentials,
			TokenURL: "https://auth.example/token",
			ClientID: "client",
		},
		Secrets: map[credential.SecretRole][]byte{credential.SecretRoleClientSecret: []byte("shh")},
	})
	if token := c.token(); token.AccessToken != "access-1" {
		t.Fatalf("token = %q", token.AccessToken)
	}
	if got := c.endpoint.lastGrantType(); got != "client_credentials" {
		t.Errorf("grant type = %q", got)
	}
	if token := c.token(); token.AccessToken != "access-1" {
		t.Errorf("token = %q, want the minted one reused", token.AccessToken)
	}
	time.Sleep(2 * time.Hour)
	if token := c.token(); token.AccessToken != "access-2" {
		t.Errorf("token = %q, want a new one after expiry", token.AccessToken)
	}
}

func testSharedRenewal(t *testing.T, c *check) {
	c.endpoint.hold = make(chan struct{})
	c.endpoint.reached = make(chan struct{})
	c.put(oauthKey, authorized(0))
	var wg sync.WaitGroup
	tokens := make([]string, 5)
	for i := range tokens {
		wg.Go(func() {
			token, err := c.service.AccessToken(c.ctx, oauthKey)
			if err != nil {
				t.Errorf("AccessToken: %v", err)
				return
			}
			tokens[i] = token.AccessToken
		})
	}
	// Whoever comes after the renewal finds its token, so when the others
	// arrive does not change the outcome.
	<-c.endpoint.reached
	close(c.endpoint.hold)
	wg.Wait()
	if n := c.endpoint.calls(); n != 1 {
		t.Errorf("the token endpoint was called %d times, want 1", n)
	}
	for i, token := range tokens {
		if token != "access-1" {
			t.Errorf("caller %d got %q", i, token)
		}
	}
}

func testNewGrantDropsTokens(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	changed := authorized(time.Hour)
	changed.OAuth.ClientID = "another-client"
	changed.Token = nil
	c.put(oauthKey, changed)
	// The old grant's access token is not handed out, and its refresh token
	// is not sent for the new one.
	if token, err := c.service.AccessToken(c.ctx, oauthKey); !errors.Is(err, credential.ErrReauthorize) {
		t.Errorf("AccessToken = %v, %v, want ErrReauthorize", token, err)
	}
	if n := c.endpoint.calls(); n != 0 {
		t.Errorf("the token endpoint was called %d times", n)
	}
}

func testSameGrantKeepsTokens(t *testing.T, c *check) {
	c.put(oauthKey, authorized(time.Hour))
	again := authorized(time.Hour)
	again.Token = nil
	again.Secrets = map[credential.SecretRole][]byte{credential.SecretRoleClientSecret: []byte("new-secret")}
	c.put(oauthKey, again)
	if token := c.token(); token.AccessToken != "first" {
		t.Errorf("token = %q, want the one kept", token.AccessToken)
	}
}

// renewWhileReplacing starts a renewal of an expired token, puts replacement
// while the token endpoint is answering it, and returns what the renewal
// returned.
func (c *check) renewWhileReplacing(replacement *credential.Credential) (*oauth2.Token, error) {
	c.t.Helper()
	c.endpoint.rotate = true
	c.endpoint.hold = make(chan struct{})
	c.endpoint.reached = make(chan struct{})
	c.put(oauthKey, authorized(0))
	type result struct {
		token *oauth2.Token
		err   error
	}
	renewed := make(chan result, 1)
	go func() {
		token, err := c.service.AccessToken(c.ctx, oauthKey)
		renewed <- result{token, err}
	}()
	<-c.endpoint.reached
	c.put(oauthKey, replacement)
	close(c.endpoint.hold)
	got := <-renewed
	return got.token, got.err
}

func testReplacedWithACurrentToken(t *testing.T, c *check) {
	replacement := authorized(time.Hour)
	replacement.Token.AccessToken = "replacement"
	replacement.Token.RefreshToken = "refresh-r"
	token, err := c.renewWhileReplacing(replacement)
	if err != nil || token == nil || token.AccessToken != "replacement" {
		t.Fatalf("the renewal returned %v, %v, want the replacement's token", token, err)
	}
	if token := c.token(); token.AccessToken != "replacement" {
		t.Errorf("stored token = %q, want the replacement's", token.AccessToken)
	}
}

func testReplacedWithAnExpiredToken(t *testing.T, c *check) {
	replacement := authorized(0)
	replacement.Token.AccessToken = "replacement"
	replacement.Token.RefreshToken = "refresh-r"
	token, err := c.renewWhileReplacing(replacement)
	if err != nil || token == nil || token.AccessToken != "access-2" {
		t.Fatalf("the renewal returned %v, %v, want a token renewed from the replacement", token, err)
	}
	if got := c.endpoint.lastRefreshToken(); got != "refresh-r" {
		t.Errorf("renewed again with refresh token %q, want the replacement's", got)
	}
}

func testRenewalOutlivesItsCaller(t *testing.T, c *check) {
	c.endpoint.rotate = true
	c.endpoint.hold = make(chan struct{})
	c.endpoint.reached = make(chan struct{})
	c.put(oauthKey, authorized(0))

	ctx, cancel := context.WithCancel(c.ctx)
	ended := make(chan error, 1)
	go func() {
		_, err := c.service.AccessToken(ctx, oauthKey)
		ended <- err
	}()
	<-c.endpoint.reached
	cancel()
	// The cancelled caller stops waiting while the token endpoint is still
	// answering.
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the cancelled caller got %v", err)
	}
	close(c.endpoint.hold)

	if token := c.token(); token.AccessToken != "access-1" {
		t.Errorf("token = %q, want the one the renewal got", token.AccessToken)
	}
	if n := c.endpoint.calls(); n != 1 {
		t.Errorf("the token endpoint was called %d times, want 1", n)
	}
}

// tokenEndpoint is an OAuth token endpoint, served in process. Each token it
// issues lasts an hour.
type tokenEndpoint struct {
	// rotate issues a new refresh token with each access token.
	rotate bool
	// refuse answers every request with invalid_grant.
	refuse bool
	// hold, when set, makes each request wait for it to close.
	hold chan struct{}
	// reached, when set, is closed when the first request arrives.
	reached     chan struct{}
	reachedOnce sync.Once

	mu       sync.Mutex
	requests []*http.Request
}

func newTokenEndpoint() *tokenEndpoint { return &tokenEndpoint{} }

func (e *tokenEndpoint) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	e.serve(rec, req)
	return rec.Result(), nil
}

func (e *tokenEndpoint) serve(w http.ResponseWriter, req *http.Request) {
	if e.reached != nil {
		e.reachedOnce.Do(func() { close(e.reached) })
	}
	if e.hold != nil {
		<-e.hold
	}
	if err := req.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	e.mu.Lock()
	e.requests = append(e.requests, req)
	n := len(e.requests)
	e.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if e.refuse {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	body := map[string]any{
		"access_token": fmt.Sprintf("access-%d", n),
		"token_type":   "Bearer",
		"expires_in":   3600,
	}
	if e.rotate {
		body["refresh_token"] = fmt.Sprintf("refresh-%d", n)
	}
	json.NewEncoder(w).Encode(body)
}

func (e *tokenEndpoint) calls() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.requests)
}

func (e *tokenEndpoint) last() *http.Request {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.requests) == 0 {
		return &http.Request{}
	}
	return e.requests[len(e.requests)-1]
}

func (e *tokenEndpoint) lastRefreshToken() string { return e.last().PostForm.Get("refresh_token") }
func (e *tokenEndpoint) lastGrantType() string    { return e.last().PostForm.Get("grant_type") }

// lastClientSecret is the client secret of the last request, sent in the body
// or in basic authentication.
func (e *tokenEndpoint) lastClientSecret() string {
	req := e.last()
	if secret := req.PostForm.Get("client_secret"); secret != "" {
		return secret
	}
	if _, secret, ok := req.BasicAuth(); ok {
		return secret
	}
	return ""
}

var (
	signingKey = credential.Key{Owner: connection, Name: "signing_keys"}
	rotation   = credential.SigningKeyRotation{SignFor: 48 * time.Hour, CheckFor: 24 * time.Hour}
)

func (c *check) signingKeys() *credential.SigningKeys {
	c.t.Helper()
	keys, err := c.service.SigningKeys(c.ctx, signingKey)
	if err != nil {
		c.t.Fatalf("SigningKeys: %v", err)
	}
	return keys
}

func (c *check) currentKeyID() string {
	c.t.Helper()
	key, ok := c.signingKeys().Current()
	if !ok {
		c.t.Fatal("no current signing key")
	}
	return key.ID
}

func (c *check) storedRoles() int {
	c.t.Helper()
	d, err := c.service.Describe(c.ctx, signingKey)
	if err != nil {
		c.t.Fatal(err)
	}
	return len(d.Roles)
}

func testSigningKeysOnSchedule(t *testing.T, c *check) {
	if err := c.service.CreateSigningKeys(c.ctx, signingKey, rotation); err != nil {
		t.Fatal(err)
	}
	first := c.currentKeyID()
	if keys := c.signingKeys(); keys.Rotation != rotation || len(keys.Keys) != 1 || len(keys.Keys[0].Secret) != 32 {
		t.Fatalf("keys = %+v", keys)
	}

	if err := c.service.RefreshSigningKeys(c.ctx, signingKey); err != nil {
		t.Fatal(err)
	}
	if got := c.currentKeyID(); got != first {
		t.Errorf("a refresh before the key is due replaced it: %s, was %s", got, first)
	}

	time.Sleep(rotation.SignFor)
	if err := c.service.RefreshSigningKeys(c.ctx, signingKey); err != nil {
		t.Fatal(err)
	}
	second := c.currentKeyID()
	if second == first {
		t.Fatal("a refresh after SignFor kept the old key")
	}
	if checking := c.signingKeys().Checking(time.Now()); len(checking) != 2 {
		t.Errorf("%d keys check after the rotation, want the new and the old", len(checking))
	}

	time.Sleep(rotation.CheckFor)
	if err := c.service.RefreshSigningKeys(c.ctx, signingKey); err != nil {
		t.Fatal(err)
	}
	keys := c.signingKeys()
	if len(keys.Keys) != 1 || keys.Keys[0].ID != second {
		t.Errorf("keys after CheckFor = %+v, want just %s", keys.Keys, second)
	}
	if roles := c.storedRoles(); roles != 1 {
		t.Errorf("%d secrets stored, want the old key's gone", roles)
	}
}

func testSigningKeysRotated(t *testing.T, c *check) {
	if err := c.service.CreateSigningKeys(c.ctx, signingKey, rotation); err != nil {
		t.Fatal(err)
	}
	first := c.currentKeyID()

	if err := c.service.RotateSigningKeys(c.ctx, signingKey, false); err != nil {
		t.Fatal(err)
	}
	second := c.currentKeyID()
	checking := c.signingKeys().Checking(time.Now())
	if second == first || len(checking) != 2 {
		t.Errorf("after a rotation the current key is %s (was %s) and %d keys check", second, first, len(checking))
	}

	if err := c.service.RotateSigningKeys(c.ctx, signingKey, true); err != nil {
		t.Fatal(err)
	}
	keys := c.signingKeys()
	if len(keys.Keys) != 1 || keys.Keys[0].ID == second {
		t.Errorf("keys after dropping the previous = %+v", keys.Keys)
	}
	if roles := c.storedRoles(); roles != 1 {
		t.Errorf("%d secrets stored, want only the current key's", roles)
	}
}

func testSigningKeySetsListed(t *testing.T, c *check) {
	other := credential.Key{Owner: other, Name: "signing_keys"}
	for _, key := range []credential.Key{signingKey, other} {
		if err := c.service.CreateSigningKeys(c.ctx, key, rotation); err != nil {
			t.Fatal(err)
		}
	}
	c.put(basicKey, basic("pw"))
	keys, err := c.service.ListSigningKeySets(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || !slices.Contains(keys, signingKey) || !slices.Contains(keys, other) {
		t.Errorf("listed %v", keys)
	}
}
