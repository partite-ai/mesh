package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/oauth"
)

type fakeClientInfoStore struct {
	info *oauth.ClientInfo
}

func (s *fakeClientInfoStore) GetOAuthClientInfo(context.Context) (*oauth.ClientInfo, error) {
	return s.info, nil
}

type fakeTokenStore struct {
	mu     sync.Mutex
	token  *oauth2.Token
	writes int
}

func (s *fakeTokenStore) GetOAuthToken(context.Context) (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, nil
}

func (s *fakeTokenStore) StoreOAuthToken(_ context.Context, token *oauth2.Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
	s.writes++
	return nil
}

func (s *fakeTokenStore) snapshot() (*oauth2.Token, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, s.writes
}

// newTokenEndpoint serves refreshed and client-credentials tokens.
func newTokenEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"fresh-token","token_type":"Bearer","refresh_token":"next-refresh","expires_in":3600}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// An expired access token is refreshed and the result written back so other
// processes reuse it rather than each refreshing separately.
func TestStoredTokenHandlerRefreshesAndPersists(t *testing.T) {
	endpoint := newTokenEndpoint(t)

	tokens := &fakeTokenStore{token: &oauth2.Token{
		AccessToken:  "stale-token",
		RefreshToken: "a-refresh-token",
		Expiry:       time.Now().Add(-time.Hour),
	}}
	handler := newStoredTokenHandler(
		AuthFlowOAuthAuthorizationCode,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", TokenURL: endpoint.URL}},
		tokens,
	)

	source, err := handler.TokenSource(context.Background())
	if err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if token.AccessToken != "fresh-token" {
		t.Errorf("access token = %q, want the refreshed one", token.AccessToken)
	}

	stored, writes := tokens.snapshot()
	if writes != 1 {
		t.Errorf("token store writes = %d, want 1", writes)
	}
	if stored.AccessToken != "fresh-token" {
		t.Errorf("stored access token = %q", stored.AccessToken)
	}

	// A second read of a still-valid token must not write again.
	if _, err := source.Token(); err != nil {
		t.Fatalf("second Token: %v", err)
	}
	if _, writes = tokens.snapshot(); writes != 1 {
		t.Errorf("token store writes = %d after a cached read, want 1", writes)
	}
}

// A still-valid token is used as is, with no refresh call and no write.
func TestStoredTokenHandlerUsesValidTokenUnchanged(t *testing.T) {
	tokens := &fakeTokenStore{token: &oauth2.Token{
		AccessToken: "good-token",
		Expiry:      time.Now().Add(time.Hour),
	}}
	handler := newStoredTokenHandler(
		AuthFlowOAuthAuthorizationCode,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", TokenURL: "http://unused.invalid/token"}},
		tokens,
	)

	source, err := handler.TokenSource(context.Background())
	if err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if token.AccessToken != "good-token" {
		t.Errorf("access token = %q, want the stored one", token.AccessToken)
	}
	if _, writes := tokens.snapshot(); writes != 0 {
		t.Errorf("token store writes = %d, want 0", writes)
	}
}

func TestClientCredentialsHandlerFetchesToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)

	handler := newStoredTokenHandler(
		AuthFlowOAuthClientCredentials,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", ClientSecret: "s", TokenURL: endpoint.URL}},
		&fakeTokenStore{},
	)

	source, err := handler.TokenSource(context.Background())
	if err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if token.AccessToken != "fresh-token" {
		t.Errorf("access token = %q", token.AccessToken)
	}
}

// An unauthorized connection has to say so in terms a user can act on.
func TestStoredTokenHandlerReportsMissingAuthorization(t *testing.T) {
	cases := []struct {
		name        string
		clientInfo  *oauth.ClientInfo
		token       *oauth2.Token
		wantMessage string
	}{
		{name: "no client", clientInfo: nil, wantMessage: "no stored OAuth client"},
		{
			name:        "no token",
			clientInfo:  &oauth.ClientInfo{ClientID: "c", TokenURL: "http://unused.invalid/token"},
			token:       nil,
			wantMessage: "has not been authorized",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newStoredTokenHandler(
				AuthFlowOAuthAuthorizationCode,
				&fakeClientInfoStore{info: tc.clientInfo},
				&fakeTokenStore{token: tc.token},
			)

			_, err := handler.TokenSource(context.Background())
			if err == nil {
				t.Fatal("expected an error")
			}
			withMessage, ok := errors.AsT[errors.ErrorWithMessage](err)
			if !ok {
				t.Fatalf("error carries no user-facing message: %v", err)
			}
			if !strings.Contains(withMessage.ErrorMessage(), tc.wantMessage) {
				t.Errorf("user message %q does not mention %q", withMessage.ErrorMessage(), tc.wantMessage)
			}
		})
	}
}

// Authorize is the escalation path. With nothing tried yet there is nothing to
// retry, so it must fail rather than loop.
func TestAuthorizeWithoutATokenFails(t *testing.T) {
	handler := newStoredTokenHandler(
		AuthFlowOAuthAuthorizationCode,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", TokenURL: "http://unused.invalid/token"}},
		&fakeTokenStore{token: &oauth2.Token{AccessToken: "t", Expiry: time.Now().Add(time.Hour)}},
	)

	resp := &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}
	if err := handler.Authorize(context.Background(), nil, resp); err == nil {
		t.Fatal("expected Authorize to fail when no token source had been built")
	}
}

// A rejection refreshes even though the token has not expired, and writes the result.
// The server's answer is what decides a token is spent, not its stated expiry.
func TestAuthorizeRefreshesAnUnexpiredToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)

	tokens := &fakeTokenStore{token: &oauth2.Token{
		AccessToken:  "accepted-until-it-was-not",
		RefreshToken: "a-refresh-token",
		Expiry:       time.Now().Add(time.Hour),
	}}
	handler := newStoredTokenHandler(
		AuthFlowOAuthAuthorizationCode,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", TokenURL: endpoint.URL}},
		tokens,
	)

	// One request goes out first, so there is something for the server to reject.
	if _, err := handler.TokenSource(context.Background()); err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	if _, writes := tokens.snapshot(); writes != 0 {
		t.Fatalf("an unexpired token was rewritten %d times", writes)
	}

	resp := &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}
	if err := handler.Authorize(context.Background(), nil, resp); err != nil {
		t.Fatalf("Authorize: %v", err)
	}

	stored, writes := tokens.snapshot()
	if stored.AccessToken != "fresh-token" {
		t.Errorf("stored %q, want the refreshed token", stored.AccessToken)
	}
	if writes != 1 {
		t.Errorf("want one write, got %d", writes)
	}

	// And the transport is handed the new one.
	source, err := handler.TokenSource(context.Background())
	if err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if token.AccessToken != "fresh-token" {
		t.Errorf("handed %q, want the refreshed token", token.AccessToken)
	}
}

// A token is written when it changes and not on every request that follows.
func TestStoredTokenHandlerWritesARefreshOnce(t *testing.T) {
	endpoint := newTokenEndpoint(t)

	tokens := &fakeTokenStore{token: &oauth2.Token{
		AccessToken:  "stale-token",
		RefreshToken: "a-refresh-token",
		Expiry:       time.Now().Add(-time.Hour),
	}}
	handler := newStoredTokenHandler(
		AuthFlowOAuthAuthorizationCode,
		&fakeClientInfoStore{info: &oauth.ClientInfo{ClientID: "c", TokenURL: endpoint.URL}},
		tokens,
	)

	// The transport asks before every outgoing request, so several in a row is the
	// ordinary case.
	for range 3 {
		if _, err := handler.TokenSource(context.Background()); err != nil {
			t.Fatalf("TokenSource: %v", err)
		}
	}

	if _, writes := tokens.snapshot(); writes != 1 {
		t.Errorf("want one write across three requests, got %d", writes)
	}
}
