package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/errors"
)

var oauthKey = credential.Key{
	Owner: credential.Owner{Kind: ConnectionCredentialOwnerKind, ID: "mcpc_1"},
	Name:  "oauth",
}

// tokenEndpoint serves renewed and client credentials tokens, and counts the
// requests.
type tokenEndpoint struct {
	*httptest.Server
	requests atomic.Int32
	refuse   atomic.Bool
}

func newTokenEndpoint(t *testing.T) *tokenEndpoint {
	t.Helper()
	e := &tokenEndpoint{}
	e.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if e.refuse.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"fresh-token","token_type":"Bearer","refresh_token":"next-refresh","expires_in":3600}`))
	}))
	t.Cleanup(e.Close)
	return e
}

// newHandler stores an authorization code credential whose token expires at
// expiry, and returns a handler over it.
func newHandler(t *testing.T, endpoint *tokenEndpoint, expiry time.Time) *storedTokenHandler {
	t.Helper()
	service := credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client())
	err := service.Put(context.Background(), oauthKey, &credential.Credential{
		Method: "oauth_authorization_code",
		OAuth: &credential.OAuth{
			Grant:    credential.GrantTypeAuthorizationCode,
			TokenURL: endpoint.URL,
			ClientID: "c",
		},
		Token: &oauth2.Token{AccessToken: "stored-token", RefreshToken: "a-refresh-token", Expiry: expiry},
	})
	if err != nil {
		t.Fatal(err)
	}
	return newStoredTokenHandler(NewCredentialTokens(service, oauthKey))
}

func handedToken(t *testing.T, handler *storedTokenHandler) string {
	t.Helper()
	source, err := handler.TokenSource(context.Background())
	if err != nil {
		t.Fatalf("TokenSource: %v", err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	return token.AccessToken
}

// An expired access token is renewed once, and the renewed one is handed out
// to the requests that follow.
func TestStoredTokenHandlerRenewsAnExpiredToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	handler := newHandler(t, endpoint, time.Now().Add(-time.Hour))
	for range 3 {
		if got := handedToken(t, handler); got != "fresh-token" {
			t.Errorf("handed %q, want the renewed token", got)
		}
	}
	if n := endpoint.requests.Load(); n != 1 {
		t.Errorf("the token endpoint was called %d times, want 1", n)
	}
}

// A still-valid token is used as is.
func TestStoredTokenHandlerUsesAValidToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	handler := newHandler(t, endpoint, time.Now().Add(time.Hour))
	if got := handedToken(t, handler); got != "stored-token" {
		t.Errorf("handed %q, want the stored one", got)
	}
	if n := endpoint.requests.Load(); n != 0 {
		t.Errorf("the token endpoint was called %d times", n)
	}
}

// An unauthorized connection has to say so in terms a user can act on.
func TestStoredTokenHandlerReportsMissingAuthorization(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	cases := []struct {
		name        string
		handler     func() *storedTokenHandler
		wantMessage string
	}{
		{
			name: "nothing stored",
			handler: func() *storedTokenHandler {
				return newStoredTokenHandler(NewCredentialTokens(credential.NewStoreService(credential.NewMemoryStore(), nil), oauthKey))
			},
			wantMessage: "has not been authorized",
		},
		{
			name: "grant refused",
			handler: func() *storedTokenHandler {
				endpoint.refuse.Store(true)
				return newHandler(t, endpoint, time.Now().Add(-time.Hour))
			},
			wantMessage: "Reconnect",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.handler().TokenSource(context.Background())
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

// Authorize is the escalation path. With nothing sent yet there is nothing to
// retry, so it must fail rather than loop.
func TestAuthorizeWithoutATokenFails(t *testing.T) {
	handler := newHandler(t, newTokenEndpoint(t), time.Now().Add(time.Hour))
	resp := &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}
	if err := handler.Authorize(context.Background(), nil, resp); err == nil {
		t.Fatal("expected Authorize to fail when no token had been sent")
	}
}

// A rejection renews even though the token has not expired: the server's
// answer is what decides a token is spent, not its stated expiry.
func TestAuthorizeRenewsAnUnexpiredToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	handler := newHandler(t, endpoint, time.Now().Add(time.Hour))
	if got := handedToken(t, handler); got != "stored-token" {
		t.Fatalf("handed %q", got)
	}

	resp := &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}
	if err := handler.Authorize(context.Background(), nil, resp); err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if got := handedToken(t, handler); got != "fresh-token" {
		t.Errorf("handed %q, want the renewed token", got)
	}
	if n := endpoint.requests.Load(); n != 1 {
		t.Errorf("the token endpoint was called %d times, want 1", n)
	}
}

// A 403 refuses the request, not the token, so the token is kept and nothing
// is renewed.
func TestAuthorizeKeepsTheTokenOnAForbiddenRequest(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	handler := newHandler(t, endpoint, time.Now().Add(time.Hour))
	if got := handedToken(t, handler); got != "stored-token" {
		t.Fatalf("handed %q", got)
	}

	resp := &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}
	if err := handler.Authorize(context.Background(), nil, resp); err == nil {
		t.Fatal("Authorize let a forbidden request be sent again")
	}
	if got := handedToken(t, handler); got != "stored-token" {
		t.Errorf("handed %q, want the stored token", got)
	}
	if n := endpoint.requests.Load(); n != 0 {
		t.Errorf("the token endpoint was called %d times, want none", n)
	}
}

// stuckTokens are tokens whose renewal waits until it is given up on, as one
// waiting for a database connection that never frees would.
type stuckTokens struct{}

func (stuckTokens) AccessToken(ctx context.Context) (*oauth2.Token, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (stuckTokens) Rejected(ctx context.Context, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

// The transport asks for a token with a context that is never cancelled. A
// renewal that is stuck still ends, so the transport does not wait forever.
func TestAStuckRenewalEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		handler := newStoredTokenHandler(stuckTokens{})
		if _, err := handler.TokenSource(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("TokenSource: err = %v, want the deadline", err)
		}

		handler.sent = "refused-token"
		if err := handler.Authorize(context.Background(), nil, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Authorize: err = %v, want the deadline", err)
		}
	})
}
