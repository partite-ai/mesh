package authz

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/pwhash"
)

type fakeAPIKeyResolver struct {
	kid  string
	hash []byte
}

func (f fakeAPIKeyResolver) GetAPIKeyExecutorByKid(ctx context.Context, kid string) (APIKeyExecutor, error) {
	if kid != f.kid {
		return nil, sql.ErrNoRows
	}
	return func(ctx context.Context, fn func(ctx context.Context, hash []byte, scopes []Scope)) {
		fn(ctx, f.hash, []Scope{ScopeMeshConverse})
	}, nil
}

// An API key authenticates as a prt_ak_ bearer token, or as deprecated basic
// auth with the key ID and secret. Basic auth whose password is a token is not
// an API key form here. A bearer token that is not an API
// key passes through untouched, for other middleware.
func TestAPIKeysMiddleware(t *testing.T) {
	const kid, secret = "4VJ6ZQ2P8W1XBY3C", "c2VjcmV0K3NlY3JldC9zZWNyZXQ"
	hash, err := pwhash.GenerateHash([]byte(secret), pwhash.CredentialTypeAPIKey)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name          string
		authorization string
		basic         bool
		want          int
		wantScopes    bool
		wantHeader    string
	}{
		{"basic auth with the key ID and secret", "", true, http.StatusOK, true, ""},
		{"basic auth with the token as password", "Basic " + base64.StdEncoding.EncodeToString([]byte("token:"+FormatAPIKeyToken(kid, secret))), false, http.StatusUnauthorized, false, ""},
		{"bearer API key", "Bearer " + FormatAPIKeyToken(kid, secret), false, http.StatusOK, true, ""},
		{"bearer with the old pak_ prefix", "Bearer pak_" + kid + "_" + secret, false, http.StatusOK, false, "Bearer pak_" + kid + "_" + secret},
		{"bearer with a wrong secret", "Bearer prt_ak_" + kid + "_wrong", false, http.StatusUnauthorized, false, ""},
		{"bearer with an unknown key", "Bearer prt_ak_UNKNOWN_" + secret, false, http.StatusUnauthorized, false, ""},
		{"bearer with no secret", "Bearer prt_ak_" + kid, false, http.StatusUnauthorized, false, ""},
		{"bearer with another prt_ subtype", "Bearer prt_xx_" + kid + "_" + secret, false, http.StatusOK, false, "Bearer prt_xx_" + kid + "_" + secret},
		{"other bearer token", "Bearer eyJhbGciOi", false, http.StatusOK, false, "Bearer eyJhbGciOi"},
		{"no credentials", "", false, http.StatusOK, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotScopes bool
			var gotHeader string
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, gotScopes = AllowedScopesFromContext(r.Context())
				gotHeader = r.Header.Get("Authorization")
			})
			r := httptest.NewRequest(http.MethodGet, "/conversations/x", nil)
			if tc.basic {
				r.SetBasicAuth(kid, secret)
			}
			if tc.authorization != "" {
				r.Header.Set("Authorization", tc.authorization)
			}
			w := httptest.NewRecorder()
			APIKeysMiddleware(fakeAPIKeyResolver{kid: kid, hash: hash}, next).ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
			if tc.want != http.StatusOK {
				return
			}
			if gotScopes != tc.wantScopes {
				t.Errorf("scopes set = %v, want %v", gotScopes, tc.wantScopes)
			}
			if gotHeader != tc.wantHeader {
				t.Errorf("Authorization = %q, want %q", gotHeader, tc.wantHeader)
			}
		})
	}
}
